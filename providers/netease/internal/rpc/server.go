package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bitaria/ncm-bridge/internal/contract"
)

const MaxStdioFrameBytes = 8 * 1024 * 1024

type RpcError struct {
	Code    int
	Message string
}

func (e *RpcError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("rpc error (%d)", e.Code)
}

func NewError(code int, message string) *RpcError {
	return &RpcError{Code: code, Message: message}
}

func NewErrorf(code int, format string, args ...any) *RpcError {
	return &RpcError{Code: code, Message: fmt.Sprintf(format, args...)}
}

type HandlerFunc func(ctx context.Context, params json.RawMessage) (any, error)

type Server struct {
	mu       sync.RWMutex
	handlers map[string]HandlerFunc
}

type Registry = Server

func defaultCapabilities() []string {
	return []string{
		contract.CapQrLogin,
		contract.CapSearch,
		contract.CapUserPlaylists,
		contract.CapDailyRecommend,
		contract.CapPersonalFm,
		contract.CapCloudDisk,
		contract.CapPodcast,
		contract.CapWordByWordLyric,
		contract.CapScrobble,
		contract.CapOptionalUnblockReplacement,
	}
}

func NewServer() *Server {
	s := &Server{
		handlers: make(map[string]HandlerFunc),
	}
	s.Register("provider.handshake", func(ctx context.Context, params json.RawMessage) (any, error) {
		return contract.ProviderHandshake{
			ProviderID:      contract.NeteaseProviderID,
			DisplayName:     "NetEase Cloud Music",
			ProtocolVersion: contract.ProviderProtocolVersion,
			Capabilities:    defaultCapabilities(),
		}, nil
	})
	return s
}

func NewRegistry() *Server {
	return NewServer()
}

func (s *Server) Register(method string, fn HandlerFunc) {
	cleaned := strings.TrimSpace(method)
	if cleaned == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn == nil {
		delete(s.handlers, cleaned)
		return
	}
	s.handlers[cleaned] = fn
}

func (s *Server) Dispatch(ctx context.Context, rawLine []byte) contract.JsonRpcResponse {
	resp, _ := s.dispatchWithErr(ctx, rawLine)
	return resp
}

func (s *Server) dispatchWithErr(ctx context.Context, rawLine []byte) (contract.JsonRpcResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := bytes.TrimSpace(rawLine)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return contract.NewErrorResponse(0, contract.ErrCodeParseError, "invalid json payload"), nil
	}
	if trimmed[0] != '{' {
		return contract.NewErrorResponse(0, contract.ErrCodeInvalidRequest, "jsonrpc request must be an object"), nil
	}
	var req contract.JsonRpcRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		var idProbe struct {
			ID uint64 `json:"id"`
		}
		_ = json.Unmarshal(trimmed, &idProbe)
		msg := "malformed jsonrpc request: " + err.Error()
		return contract.NewErrorResponse(idProbe.ID, contract.ErrCodeInvalidRequest, msg), nil
	}
	if err := req.Validate(); err != nil {
		return contract.NewErrorResponse(req.ID, contract.ErrCodeInvalidRequest, err.Error()), nil
	}

	s.mu.RLock()
	fn, exists := s.handlers[req.Method]
	s.mu.RUnlock()
	if !exists {
		return contract.NewErrorResponse(req.ID, contract.ErrCodeMethodNotFound, "method not found: "+req.Method), nil
	}

	res, err := invokeSafely(ctx, fn, req.Params)
	if err != nil {
		var rpcErr *RpcError
		if errors.As(err, &rpcErr) && rpcErr != nil {
			return contract.NewErrorResponse(req.ID, rpcErr.Code, rpcErr.Error()), err
		}
		return contract.NewErrorResponse(req.ID, contract.ErrCodeInternalError, err.Error()), err
	}
	okResp, marshalErr := contract.NewOkResponse(req.ID, res)
	if marshalErr != nil {
		return contract.NewErrorResponse(req.ID, contract.ErrCodeInternalError, marshalErr.Error()), marshalErr
	}
	return okResp, nil
}

func invokeSafely(ctx context.Context, fn HandlerFunc, params json.RawMessage) (res any, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("handler panic: %v", rec)
		}
	}()
	return fn(ctx, params)
}

type syncLineWriter struct {
	mu     sync.Mutex
	out    io.Writer
	closed bool
}

func (w *syncLineWriter) close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
}

func (w *syncLineWriter) writeResponse(resp contract.JsonRpcResponse) error {
	encoded, err := json.Marshal(resp)
	if err != nil {
		fallback := contract.NewErrorResponse(resp.ID, contract.ErrCodeInternalError, err.Error())
		encoded, err = json.Marshal(fallback)
		if err != nil {
			return err
		}
	}
	encoded = append(encoded, '\n')

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	written := 0
	for written < len(encoded) {
		n, writeErr := w.out.Write(encoded[written:])
		written += n
		if writeErr != nil {
			return writeErr
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	writer := &syncLineWriter{out: out}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), MaxStdioFrameBytes)

	var eofReached atomic.Bool
	var wg sync.WaitGroup

	for scanner.Scan() {
		trimmed := bytes.TrimSpace(scanner.Bytes())
		if len(trimmed) == 0 {
			continue
		}
		frame := make([]byte, len(trimmed))
		copy(frame, trimmed)

		wg.Add(1)
		go func(line []byte) {
			defer wg.Done()
			resp, handlerErr := s.dispatchWithErr(runCtx, line)
			if eofReached.Load() && errors.Is(handlerErr, context.Canceled) {
				return
			}
			_ = writer.writeResponse(resp)
		}(frame)
	}

	scanErr := scanner.Err()
	eofReached.Store(true)
	cancel()
	waitCh := make(chan struct{})
	go func() {
		wg.Wait()
		close(waitCh)
	}()
	select {
	case <-waitCh:
	case <-time.After(200 * time.Millisecond):
		writer.close()
	}

	if scanErr != nil {
		return scanErr
	}
	return nil
}

func (s *Server) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		defer r.Body.Close()
		limited := io.LimitReader(r.Body, MaxStdioFrameBytes+1)
		body, err := io.ReadAll(limited)
		if err != nil {
			http.Error(w, "failed to read request body", http.StatusBadRequest)
			return
		}
		if len(body) > MaxStdioFrameBytes {
			http.Error(w, "request frame exceeds maximum size", http.StatusRequestEntityTooLarge)
			return
		}
		resp := s.Dispatch(r.Context(), body)
		encoded, err := json.Marshal(resp)
		if err != nil {
			fallback := contract.NewErrorResponse(resp.ID, contract.ErrCodeInternalError, err.Error())
			encoded, _ = json.Marshal(fallback)
		}
		encoded = append(encoded, '\n')
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encoded)
	})
	return mux
}

func (s *Server) ServeDebugHTTP(ctx context.Context, addr string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Handler:           s.HTTPHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}
	done := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(shutdownCtx)
		case <-done:
		}
	}()
	serveErr := httpSrv.Serve(ln)
	close(done)
	<-shutdownDone
	if errors.Is(serveErr, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return serveErr
}
