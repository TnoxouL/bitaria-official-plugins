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
	"testing"
	"time"

	"bitaria/ncm-bridge/internal/contract"
)

func TestDefaultProviderHandshake(t *testing.T) {
	srv := NewServer()
	rawReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"provider.handshake","params":{}}`)
	resp := srv.Dispatch(context.Background(), rawReq)
	if resp.Error != nil {
		t.Fatalf("unexpected handshake error: %+v", resp.Error)
	}
	if resp.ID != 1 || !resp.HasRes {
		t.Fatalf("unexpected response metadata: %+v", resp)
	}
	var hs contract.ProviderHandshake
	if err := json.Unmarshal(resp.Result, &hs); err != nil {
		t.Fatalf("unmarshal ProviderHandshake failed: %v", err)
	}
	if hs.ProviderID != contract.NeteaseProviderID {
		t.Fatalf("expected provider_id %q, got %q", contract.NeteaseProviderID, hs.ProviderID)
	}
	if hs.DisplayName != "NetEase Cloud Music" {
		t.Fatalf("expected display_name NetEase Cloud Music, got %q", hs.DisplayName)
	}
	if hs.ProtocolVersion != contract.ProviderProtocolVersion {
		t.Fatalf("expected protocol_version %d, got %d", contract.ProviderProtocolVersion, hs.ProtocolVersion)
	}
	wantCaps := []string{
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
	if len(hs.Capabilities) != len(wantCaps) {
		t.Fatalf("expected %d capabilities, got %v", len(wantCaps), hs.Capabilities)
	}
	capSet := make(map[string]bool, len(hs.Capabilities))
	for _, c := range hs.Capabilities {
		capSet[c] = true
	}
	for _, want := range wantCaps {
		if !capSet[want] {
			t.Fatalf("missing capability %q in %v", want, hs.Capabilities)
		}
	}
}

func TestServeStdioConcurrentMultiplexedLargeFrameAndCleanEOF(t *testing.T) {
	srv := NewServer()

	type echoReq struct {
		DelayMs int    `json:"delay_ms"`
		Payload string `json:"payload"`
	}
	type echoRes struct {
		Echo string `json:"echo"`
	}

	slowStarted := make(chan struct{}, 1)
	srv.Register("test.echo", func(ctx context.Context, params json.RawMessage) (any, error) {
		var p echoReq
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, NewError(contract.ErrCodeInvalidParams, err.Error())
		}
		if p.DelayMs >= 90 {
			select {
			case slowStarted <- struct{}{}:
			default:
			}
		}
		if p.DelayMs > 0 {
			timer := time.NewTimer(time.Duration(p.DelayMs) * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		return echoRes{Echo: p.Payload}, nil
	})

	srv.Register("test.biz_err", func(ctx context.Context, params json.RawMessage) (any, error) {
		return nil, NewError(contract.ErrCodeNeedLogin, "login required")
	})

	srv.Register("test.internal_err", func(ctx context.Context, params json.RawMessage) (any, error) {
		return nil, errors.New("unexpected crash detail")
	})

	hangEntered := make(chan struct{})
	hangCanceled := make(chan struct{})
	srv.Register("test.hang_until_eof", func(ctx context.Context, params json.RawMessage) (any, error) {
		close(hangEntered)
		<-ctx.Done()
		close(hangCanceled)
		return nil, ctx.Err()
	})

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	serveDone := make(chan error, 1)
	go func() {
		err := srv.ServeStdio(context.Background(), inR, outW)
		_ = inR.Close()
		_ = outW.Close()
		serveDone <- err
	}()

	type collected struct {
		order []uint64
		byID  map[uint64]contract.JsonRpcResponse
		err   error
	}
	readCh := make(chan collected, 1)
	const expectedBeforeEOF = 8
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 64*1024), MaxStdioFrameBytes)
		res := collected{byID: make(map[uint64]contract.JsonRpcResponse)}
		for len(res.order) < expectedBeforeEOF && sc.Scan() {
			var decoded contract.JsonRpcResponse
			if err := json.Unmarshal(sc.Bytes(), &decoded); err != nil {
				res.err = fmt.Errorf("decode line failed: %w", err)
				break
			}
			res.order = append(res.order, decoded.ID)
			res.byID[decoded.ID] = decoded
		}
		if res.err == nil {
			res.err = sc.Err()
		}
		go func() {
			_, _ = io.Copy(io.Discard, outR)
		}()
		readCh <- res
	}()

	largePayload := strings.Repeat("HIFI-PCM-24BIT-192KHZ-", 12000)
	if len(largePayload) <= 200*1024 {
		t.Fatalf("expected large payload > 200KB, got %d", len(largePayload))
	}

	writeLine := func(line string) {
		t.Helper()
		if _, err := io.WriteString(inW, line+"\n"); err != nil {
			t.Fatalf("write request line failed: %v", err)
		}
	}

	writeLine(`{"jsonrpc":"2.0","id":1,"method":"test.echo","params":{"delay_ms":100,"payload":"slow"}}`)
	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for slow request to start")
	}
	writeLine(`{"jsonrpc":"2.0","id":2,"method":"test.echo","params":{"delay_ms":45,"payload":"medium"}}`)
	writeLine(`{"jsonrpc":"2.0","id":3,"method":"test.echo","params":{"delay_ms":5,"payload":"fast"}}`)
	writeLine("")

	largeParams, err := json.Marshal(echoReq{DelayMs: 10, Payload: largePayload})
	if err != nil {
		t.Fatalf("marshal large params failed: %v", err)
	}
	largeFrame := fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"test.echo","params":%s}`, string(largeParams))
	writeLine(largeFrame)
	writeLine(`{"jsonrpc":"2.0","id":5,"method":"unknown.method","params":{}}`)
	writeLine(`{"jsonrpc":"1.0","id":6,"method":"test.echo","params":{}}`)
	writeLine(`{"jsonrpc":"2.0","id":7,"method":"test.biz_err","params":{}}`)
	writeLine(`{"jsonrpc":"2.0","id":8,"method":"test.internal_err","params":{}}`)

	var batch collected
	select {
	case batch = <-readCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out reading multiplexed responses")
	}
	if batch.err != nil {
		t.Fatalf("response reader failed: %v", batch.err)
	}

	posOf := func(id uint64) int {
		for idx, got := range batch.order {
			if got == id {
				return idx
			}
		}
		return -1
	}
	if posOf(3) < 0 || posOf(1) < 0 || posOf(3) >= posOf(1) {
		t.Fatalf("expected fast request id=3 before slow request id=1, order=%v", batch.order)
	}

	checkEcho := func(id uint64, want string) {
		t.Helper()
		resp, ok := batch.byID[id]
		if !ok || resp.Error != nil {
			t.Fatalf("id=%d unexpected response: %+v", id, resp)
		}
		var out echoRes
		if err := json.Unmarshal(resp.Result, &out); err != nil {
			t.Fatalf("id=%d decode result failed: %v", id, err)
		}
		if out.Echo != want {
			t.Fatalf("id=%d payload mismatch: got len=%d want len=%d", id, len(out.Echo), len(want))
		}
	}
	checkEcho(1, "slow")
	checkEcho(2, "medium")
	checkEcho(3, "fast")
	checkEcho(4, largePayload)

	if batch.byID[5].Error == nil || batch.byID[5].Error.Code != contract.ErrCodeMethodNotFound {
		t.Fatalf("expected id=5 MethodNotFound, got %+v", batch.byID[5])
	}
	if batch.byID[6].Error == nil || batch.byID[6].Error.Code != contract.ErrCodeInvalidRequest {
		t.Fatalf("expected id=6 InvalidRequest, got %+v", batch.byID[6])
	}
	if batch.byID[7].Error == nil || batch.byID[7].Error.Code != contract.ErrCodeNeedLogin {
		t.Fatalf("expected id=7 NeedLogin preserved, got %+v", batch.byID[7])
	}
	if batch.byID[8].Error == nil || batch.byID[8].Error.Code != contract.ErrCodeInternalError {
		t.Fatalf("expected id=8 InternalError mapped, got %+v", batch.byID[8])
	}

	writeLine(`{"jsonrpc":"2.0","id":99,"method":"test.hang_until_eof","params":{}}`)
	select {
	case <-hangEntered:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for hanging handler to start")
	}

	_ = inW.Close()

	select {
	case <-hangCanceled:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected in-flight handler context canceled on stdin EOF")
	}

	select {
	case serveErr := <-serveDone:
		if serveErr != nil {
			t.Fatalf("expected ServeStdio to exit cleanly with nil on EOF, got %v", serveErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("ServeStdio did not return promptly after stdin EOF")
	}
}

func TestDispatchParseErrorAndServeDebugHTTP(t *testing.T) {
	srv := NewServer()
	badResp := srv.Dispatch(context.Background(), []byte("{malformed json"))
	if badResp.Error == nil || badResp.Error.Code != contract.ErrCodeParseError {
		t.Fatalf("expected ParseError for malformed JSON, got %+v", badResp)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe free port failed: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ServeDebugHTTP(ctx, addr)
	}()

	endpoint := "http://" + addr + "/rpc"
	var httpResp *http.Response
	for i := 0; i < 40; i++ {
		reqBody := bytes.NewBufferString(`{"jsonrpc":"2.0","id":42,"method":"provider.handshake"}`)
		httpResp, err = http.Post(endpoint, "application/json", reqBody)
		if err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("POST /rpc failed: %v", err)
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", httpResp.StatusCode)
	}
	rawBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		t.Fatalf("read HTTP body failed: %v", err)
	}
	var rpcResp contract.JsonRpcResponse
	if err := json.Unmarshal(rawBody, &rpcResp); err != nil {
		t.Fatalf("unmarshal HTTP rpc response failed: %v", err)
	}
	if rpcResp.ID != 42 || rpcResp.Error != nil {
		t.Fatalf("unexpected HTTP rpc response: %+v", rpcResp)
	}

	getResp, err := http.Get(endpoint)
	if err != nil {
		t.Fatalf("GET /rpc failed: %v", err)
	}
	_ = getResp.Body.Close()
	if getResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /rpc, got %d", getResp.StatusCode)
	}

	cancel()
	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			t.Fatalf("expected ServeDebugHTTP clean shutdown, got %v", serveErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("ServeDebugHTTP did not shut down after context cancel")
	}

	batchIn := strings.NewReader(`{"jsonrpc":"2.0","id":77,"method":"provider.handshake"}` + "\n")
	var batchOut bytes.Buffer
	if err := srv.ServeStdio(context.Background(), batchIn, &batchOut); err != nil {
		t.Fatalf("batch ServeStdio failed: %v", err)
	}
	var batchResp contract.JsonRpcResponse
	if err := json.Unmarshal(bytes.TrimSpace(batchOut.Bytes()), &batchResp); err != nil {
		t.Fatalf("unmarshal batch response failed: %v", err)
	}
	if batchResp.ID != 77 || batchResp.Error != nil {
		t.Fatalf("unexpected batch response: %+v", batchResp)
	}
}
