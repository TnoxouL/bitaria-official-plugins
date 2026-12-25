package stream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
	"github.com/go-musicfox/netease-music/util"
)

const (
	MethodResolveStream = "track.resolve_stream"

	defaultNeteaseOrigin    = "https://music.163.com"
	defaultInterfaceOrigin  = "https://interface.music.163.com"
	eapiSongUrlV1Path       = "/eapi/song/enhance/player/url/v1"
	eapiSongUrlV1SignPath   = "/api/song/enhance/player/url/v1"
	mobileClientOS          = "android"
	mobileClientAppVer      = "9.1.78"
	mobileClientOSVer       = "14"
	mobileClientVersionCode = "9001078"
	maxStreamRespBytes      = 8 * 1024 * 1024

	DefaultStreamReferer   = "https://music.163.com/"
	DefaultStreamUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

	copyrightPlaceholderPathSuffix = "/resource/n2/73/84/3759149332.mp3"
	copyrightPlaceholderFileName   = "3759149332.mp3"
)

var (
	unmSwitchMu         sync.Mutex
	canonicalNeteaseURL = mustParseStreamURL(defaultNeteaseOrigin)
)

func mustParseStreamURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return u
}

type UpstreamFetchFunc func(ctx context.Context, id string, level string) (float64, []byte, error)

type ResolveStreamParams struct {
	ID           string `json:"id"`
	Level        string `json:"level"`
	AllowUnblock bool   `json:"allow_unblock"`
}

type Option func(*Service)

func WithPrimaryFetcher(fn UpstreamFetchFunc) Option {
	return func(s *Service) {
		if fn != nil {
			s.primaryFetcher = fn
		}
	}
}

func WithUnblockFetcher(fn UpstreamFetchFunc) Option {
	return func(s *Service) {
		if fn != nil {
			s.unblockFetcher = fn
		}
	}
}

func WithBaseURL(baseURL string) Option {
	return func(s *Service) {
		s.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

func WithNowFunc(fn func() time.Time) Option {
	return func(s *Service) {
		if fn != nil {
			s.nowFunc = fn
		}
	}
}

func WithStreamHeaders(headers []contract.HeaderPair) Option {
	return func(s *Service) {
		if len(headers) > 0 {
			copied := make([]contract.HeaderPair, len(headers))
			copy(copied, headers)
			s.defaultHeaders = copied
		}
	}
}

type Service struct {
	jar            *gateway.SessionCookieJar
	httpClient     *http.Client
	baseURL        string
	nowFunc        func() time.Time
	primaryFetcher UpstreamFetchFunc
	unblockFetcher UpstreamFetchFunc
	defaultHeaders []contract.HeaderPair
}

func NewService(jar *gateway.SessionCookieJar, opts ...Option) *Service {
	globalJar := gateway.InitGlobalJar()
	targetJar := jar
	if targetJar == nil {
		targetJar = globalJar
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   4 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
	}
	svc := &Service{
		jar: targetJar,
		httpClient: &http.Client{
			Jar:       targetJar,
			Transport: transport,
			Timeout:   8 * time.Second,
		},
		nowFunc:        time.Now,
		defaultHeaders: defaultStreamHeaders(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	if svc.primaryFetcher == nil {
		svc.primaryFetcher = svc.defaultPrimaryFetch
	}
	if svc.unblockFetcher == nil {
		svc.unblockFetcher = svc.defaultUnblockFetch
	}
	return svc
}

func RegisterHandlers(srv *rpc.Server, jar *gateway.SessionCookieJar) {
	if srv == nil {
		return
	}
	NewService(jar).Register(srv)
}

func (s *Service) Register(srv *rpc.Server) {
	if srv == nil {
		return
	}
	srv.Register(MethodResolveStream, s.HandleResolveStream)
}

func (s *Service) HandleResolveStream(ctx context.Context, rawParams json.RawMessage) (any, error) {
	params, err := parseResolveStreamParams(rawParams)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 11*time.Second)
	defer cancel()
	return s.ResolveStream(reqCtx, params)
}

func (s *Service) ResolveStream(
	ctx context.Context,
	params ResolveStreamParams,
) (contract.ResolvedAudioStream, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return contract.ResolvedAudioStream{}, err
	}

	cleanedID := strings.TrimSpace(params.ID)
	if cleanedID == "" {
		return contract.ResolvedAudioStream{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"track id must not be empty",
		)
	}

	cleanedLevel, err := contract.ValidateQualityTier(params.Level)
	if err != nil {
		return contract.ResolvedAudioStream{}, rpc.NewError(
			contract.ErrCodeUnsupportedQualityTier,
			err.Error(),
		)
	}

	code, body, fetchErr := s.primaryFetcher(ctx, cleanedID, cleanedLevel)
	if err := checkUpstreamFetch(code, body, fetchErr); err != nil {
		return contract.ResolvedAudioStream{}, err
	}

	now := s.nowFunc()
	primary, err := s.parseStreamCandidate(body, now)
	if err != nil {
		return contract.ResolvedAudioStream{}, err
	}

	if shouldStepDownToLossless(cleanedLevel, primary) {
		fbCode, fbBody, fbErr := s.primaryFetcher(ctx, cleanedID, "lossless")
		if checkUpstreamFetch(fbCode, fbBody, fbErr) == nil {
			if fbCandidate, parseErr := s.parseStreamCandidate(fbBody, s.nowFunc()); parseErr == nil &&
				fbCandidate.hasValidURL &&
				!fbCandidate.isFreeTrial &&
				isLosslessCandidate(fbCandidate) {
				primary = fbCandidate
			}
		}
	}

	if !params.AllowUnblock {
		if !primary.hasValidURL {
			return contract.ResolvedAudioStream{}, unavailableStreamError(cleanedID)
		}
		return primary.stream, nil
	}

	if primary.hasValidURL && !primary.isFreeTrial {
		return primary.stream, nil
	}

	uCode, uBody, uErr := s.unblockFetcher(ctx, cleanedID, cleanedLevel)
	if uErr != nil && (errors.Is(uErr, context.Canceled) || errors.Is(uErr, context.DeadlineExceeded)) {
		return contract.ResolvedAudioStream{}, uErr
	}
	if checkUpstreamFetch(uCode, uBody, uErr) == nil {
		unblocked, parseErr := s.parseStreamCandidate(uBody, s.nowFunc())
		if parseErr == nil &&
			unblocked.hasValidURL &&
			!unblocked.isFreeTrial &&
			(!primary.hasValidURL || unblocked.stream.URL != primary.stream.URL) {
			resolved := unblocked.stream
			resolved.OriginTag = contract.NewUnblockedOriginTag()
			return resolved, nil
		}
	}

	if primary.hasValidURL {
		return primary.stream, nil
	}
	return contract.ResolvedAudioStream{}, unavailableStreamError(cleanedID)
}

func isLosslessCandidate(candidate streamCandidate) bool {
	if !candidate.hasValidURL {
		return false
	}
	if candidate.stream.ContainerHint != nil {
		container := strings.ToLower(strings.TrimSpace(*candidate.stream.ContainerHint))
		if container == "flac" || container == "wav" || container == "alac" {
			return true
		}
	}
	return candidate.stream.DeclaredBitrateBps != nil && *candidate.stream.DeclaredBitrateBps >= 500000
}

func shouldStepDownToLossless(requestedLevel string, candidate streamCandidate) bool {
	if !candidate.hasValidURL || candidate.isFreeTrial || isLosslessCandidate(candidate) {
		return false
	}
	switch requestedLevel {
	case "hires", "jymaster", "jyeffect", "sky", "vivid", "dolby":
		return true
	default:
		return false
	}
}

func (s *Service) effectiveOrigin() string {
	if s.baseURL != "" {
		return s.baseURL
	}
	return defaultNeteaseOrigin
}

func (s *Service) defaultPrimaryFetch(ctx context.Context, id string, level string) (float64, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	if s.baseURL != "" {
		payload := map[string]any{
			"ids":        "[" + id + "]",
			"level":      level,
			"encodeType": "flac",
		}
		if level == "sky" {
			payload["immerseType"] = "c51"
		}
		endpoint := s.baseURL + "/weapi/song/enhance/player/url/v1"
		if s.jar != nil {
			return util.CallWeapi(endpoint, payload, s.jar)
		}
		return util.CallWeapi(endpoint, payload)
	}

	return s.postEapiPrimary(ctx, id, level)
}

func (s *Service) postEapiPrimary(ctx context.Context, id string, level string) (float64, []byte, error) {
	jarCookies := s.jar.Cookies(canonicalNeteaseURL)
	csrfToken := util.CookieValueByName(jarCookies, "__csrf", "")
	musicU := util.CookieValueByName(jarCookies, "MUSIC_U", "")
	musicA := util.CookieValueByName(jarCookies, "MUSIC_A", "")
	deviceID := util.CookieValueByName(jarCookies, "sDeviceId", "")

	now := s.nowFunc()
	header := map[string]string{
		"os":          mobileClientOS,
		"appver":      mobileClientAppVer,
		"osver":       mobileClientOSVer,
		"versioncode": mobileClientVersionCode,
		"deviceId":    deviceID,
		"mobilename":  "",
		"buildver":    strconv.FormatInt(now.Unix(), 10),
		"resolution":  "1920x1080",
		"__csrf":      csrfToken,
		"channel":     "",
		"requestId":   strconv.FormatInt(now.UnixMilli(), 10) + "_" + strconv.Itoa(rand.Intn(1000)),
	}
	if musicU != "" {
		header["MUSIC_U"] = musicU
	}
	if musicA != "" {
		header["MUSIC_A"] = musicA
	}

	eapiPayload := map[string]any{
		"ids":        "[" + id + "]",
		"level":      level,
		"encodeType": "flac",
		"header":     header,
	}
	if level == "sky" {
		eapiPayload["immerseType"] = "c51"
	}
	encrypted := util.Eapi(eapiSongUrlV1SignPath, eapiPayload)
	form := url.Values{}
	form.Set("params", encrypted["params"])

	endpoint := defaultInterfaceOrigin + eapiSongUrlV1Path
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return 0, nil, rpc.NewErrorf(contract.ErrCodeInternalError, "build eapi stream request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", DefaultStreamUserAgent)
	req.Header.Set("Referer", defaultNeteaseOrigin)
	req.Header.Set("os", mobileClientOS)
	req.Header.Set("appver", mobileClientAppVer)
	for k, v := range header {
		if v != "" {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream eapi stream request failed: %v",
			err,
		)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxStreamRespBytes+1)
	body, readErr := io.ReadAll(limited)
	if readErr != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"read eapi stream response failed: %v",
			readErr,
		)
	}
	if len(body) > maxStreamRespBytes {
		return 0, nil, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream eapi stream response exceeds size limit",
		)
	}
	return float64(resp.StatusCode), body, nil
}

func (s *Service) defaultUnblockFetch(ctx context.Context, id string, level string) (float64, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	br := qualityTierToUnblockBitrate(level)
	payload := map[string]string{
		"ids": "[" + id + "]",
		"br":  br,
	}
	endpoint := s.effectiveOrigin() + "/api/song/enhance/player/url"

	if s.baseURL != "" {
		unmSwitchMu.Lock()
		defer unmSwitchMu.Unlock()
		util.UNMSwitch = false
		opts := &util.Options{
			Crypto:  "weapi",
			Cookies: []*http.Cookie{{Name: "os", Value: "pc"}},
			SkipUNM: true,
		}
		code, body, _ := util.CreateRequest(http.MethodPost, endpoint, payload, opts)
		return code, body, nil
	}

	unmSwitchMu.Lock()
	defer unmSwitchMu.Unlock()
	if len(util.Sources) == 0 {
		util.Sources = []string{"kuwo", "kugou", "migu"}
		util.ConfigReload()
	}
	util.UNMSwitch = true
	defer func() {
		util.UNMSwitch = false
	}()

	cookies := []*http.Cookie{{Name: "os", Value: "pc"}}
	if s.jar != nil {
		if parsedOrigin, err := url.Parse(defaultNeteaseOrigin); err == nil {
			cookies = append(cookies, s.jar.Cookies(parsedOrigin)...)
		}
	}
	opts := &util.Options{
		Crypto:  "weapi",
		Cookies: cookies,
		SkipUNM: false,
	}
	code, body, _ := util.CreateRequest(http.MethodPost, endpoint, payload, opts)
	return code, body, nil
}

func defaultStreamHeaders() []contract.HeaderPair {
	return []contract.HeaderPair{
		{
			Name:  "User-Agent",
			Value: DefaultStreamUserAgent,
		},
		{
			Name:  "Referer",
			Value: DefaultStreamReferer,
		},
	}
}

func (s *Service) cloneHeaders() []contract.HeaderPair {
	if len(s.defaultHeaders) == 0 {
		return defaultStreamHeaders()
	}
	out := make([]contract.HeaderPair, len(s.defaultHeaders))
	copy(out, s.defaultHeaders)
	return out
}

func parseResolveStreamParams(raw json.RawMessage) (ResolveStreamParams, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{' {
		return ResolveStreamParams{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"track.resolve_stream params must be a json object",
		)
	}
	var parsed ResolveStreamParams
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return ResolveStreamParams{}, rpc.NewErrorf(
			contract.ErrCodeInvalidParams,
			"invalid track.resolve_stream params: %v",
			err,
		)
	}
	return parsed, nil
}

func checkUpstreamFetch(code float64, body []byte, fetchErr error) error {
	if fetchErr != nil {
		if errors.Is(fetchErr, context.Canceled) || errors.Is(fetchErr, context.DeadlineExceeded) {
			return fetchErr
		}
		var rpcErr *rpc.RpcError
		if errors.As(fetchErr, &rpcErr) && rpcErr != nil {
			return rpcErr
		}
		if len(bytes.TrimSpace(body)) > 0 {
			return gateway.InspectUpstreamResponse(code, body)
		}
		return rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream stream request failed: %v",
			fetchErr,
		)
	}
	return gateway.InspectUpstreamResponse(code, body)
}

func unavailableStreamError(trackID string) error {
	return rpc.NewErrorf(
		contract.ErrCodeStreamUnavailable,
		"audio stream is unavailable for track %s",
		trackID,
	)
}

func qualityTierToUnblockBitrate(level string) string {
	switch level {
	case "standard":
		return "128000"
	case "higher":
		return "192000"
	case "exhigh":
		return "320000"
	default:
		return "999000"
	}
}

func IsCopyrightPlaceholderURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	pathPart := extractNormalizedURLPath(trimmed)
	if pathPart == "" {
		return false
	}
	return strings.HasSuffix(pathPart, copyrightPlaceholderPathSuffix) ||
		strings.HasSuffix(pathPart, "/"+copyrightPlaceholderFileName) ||
		pathPart == copyrightPlaceholderFileName
}

func extractNormalizedURLPath(rawURL string) string {
	if parsed, err := url.Parse(rawURL); err == nil && parsed.Path != "" {
		return strings.ToLower(strings.TrimRight(parsed.Path, "/"))
	}
	cut := rawURL
	if idx := strings.IndexAny(cut, "?#"); idx >= 0 {
		cut = cut[:idx]
	}
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(cut), "/"))
}

func isUsableStreamURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || IsCopyrightPlaceholderURL(trimmed) {
		return false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return scheme == "http" || scheme == "https"
}

type upstreamEnvelope struct {
	Data json.RawMessage `json:"data"`
}

type upstreamSongEntry struct {
	URL           *string         `json:"url"`
	Br            json.RawMessage `json:"br"`
	Size          json.RawMessage `json:"size"`
	Expi          json.RawMessage `json:"expi"`
	Type          json.RawMessage `json:"type"`
	EncodeType    json.RawMessage `json:"encodeType"`
	FreeTrialInfo json.RawMessage `json:"freeTrialInfo"`
}

type upstreamFreeTrial struct {
	Start json.RawMessage `json:"start"`
	End   json.RawMessage `json:"end"`
}

type streamCandidate struct {
	hasValidURL bool
	isFreeTrial bool
	stream      contract.ResolvedAudioStream
}

func (s *Service) parseStreamCandidate(body []byte, now time.Time) (streamCandidate, error) {
	var env upstreamEnvelope
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return streamCandidate{}, err
	}
	entry, hasEntry, err := decodeFirstSongEntry(env.Data)
	if err != nil {
		return streamCandidate{}, err
	}
	if !hasEntry {
		return streamCandidate{}, nil
	}

	isTrial, startMs, endMs, err := parseFreeTrialWindow(entry.FreeTrialInfo)
	if err != nil {
		return streamCandidate{}, err
	}

	rawURL := ""
	if entry.URL != nil {
		rawURL = strings.TrimSpace(*entry.URL)
	}
	if !isUsableStreamURL(rawURL) {
		return streamCandidate{
			hasValidURL: false,
			isFreeTrial: isTrial,
		}, nil
	}

	origin := contract.NewOfficialOriginTag()
	if isTrial {
		origin = contract.NewFreeTrialOriginTag(startMs, endMs)
	}

	resolved := contract.ResolvedAudioStream{
		URL:                rawURL,
		Headers:            s.cloneHeaders(),
		ContainerHint:      extractContainerHint(entry.Type, entry.EncodeType),
		DeclaredBitrateBps: parsePositiveUint32(entry.Br),
		SizeBytes:          parsePositiveUint64(entry.Size),
		ExpiresAtUnixMs:    computeExpiresAtUnixMs(now, entry.Expi),
		OriginTag:          origin,
	}
	return streamCandidate{
		hasValidURL: true,
		isFreeTrial: isTrial,
		stream:      resolved,
	}, nil
}

func decodeFirstSongEntry(rawData json.RawMessage) (upstreamSongEntry, bool, error) {
	trimmed := bytes.TrimSpace(rawData)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return upstreamSongEntry{}, false, nil
	}
	switch trimmed[0] {
	case '[':
		var list []upstreamSongEntry
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return upstreamSongEntry{}, false, rpc.NewErrorf(
				contract.ErrCodeUpstreamInvalidResponse,
				"failed to decode upstream song url array: %v",
				err,
			)
		}
		if len(list) == 0 {
			return upstreamSongEntry{}, false, nil
		}
		return list[0], true, nil
	case '{':
		var single upstreamSongEntry
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return upstreamSongEntry{}, false, rpc.NewErrorf(
				contract.ErrCodeUpstreamInvalidResponse,
				"failed to decode upstream song url object: %v",
				err,
			)
		}
		return single, true, nil
	default:
		return upstreamSongEntry{}, false, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream song url data field has unexpected json type",
		)
	}
}

func parseFreeTrialWindow(raw json.RawMessage) (bool, uint64, uint64, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false, 0, 0, nil
	}
	if trimmed[0] != '{' {
		return false, 0, 0, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream freeTrialInfo field must be an object or null",
		)
	}
	var trial upstreamFreeTrial
	if err := json.Unmarshal(trimmed, &trial); err != nil {
		return false, 0, 0, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"failed to decode freeTrialInfo: %v",
			err,
		)
	}
	startMs := secondsFieldToMillis(trial.Start)
	endMs := secondsFieldToMillis(trial.End)
	if endMs < startMs {
		endMs = startMs
	}
	return true, startMs, endMs, nil
}

func secondsFieldToMillis(raw json.RawMessage) uint64 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	if intVal, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if intVal <= 0 {
			return 0
		}
		if uint64(intVal) > math.MaxUint64/1000 {
			return math.MaxUint64
		}
		return uint64(intVal) * 1000
	}
	fltVal, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(fltVal) || math.IsInf(fltVal, 0) || fltVal <= 0 {
		return 0
	}
	ms := math.Round(fltVal * 1000)
	if ms >= float64(math.MaxUint64) {
		return math.MaxUint64
	}
	return uint64(ms)
}

func extractContainerHint(rawType json.RawMessage, rawEncodeType json.RawMessage) *string {
	for _, candidate := range []json.RawMessage{rawType, rawEncodeType} {
		cleaned := decodeLowerToken(candidate)
		if cleaned != "" {
			return &cleaned
		}
	}
	return nil
}

func decodeLowerToken(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return ""
	}
	cleaned := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "."))
	return cleaned
}

func parsePositiveInt64(raw json.RawMessage) (int64, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, false
	}
	if intVal, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if intVal > 0 {
			return intVal, true
		}
		return 0, false
	}
	fltVal, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(fltVal) || math.IsInf(fltVal, 0) || fltVal <= 0 {
		return 0, false
	}
	if fltVal > float64(math.MaxInt64) {
		return math.MaxInt64, true
	}
	intVal := int64(fltVal)
	if intVal <= 0 {
		return 0, false
	}
	return intVal, true
}

func parsePositiveUint32(raw json.RawMessage) *uint32 {
	val, ok := parsePositiveInt64(raw)
	if !ok {
		return nil
	}
	var out uint32
	if val > math.MaxUint32 {
		out = math.MaxUint32
	} else {
		out = uint32(val)
	}
	return &out
}

func parsePositiveUint64(raw json.RawMessage) *uint64 {
	val, ok := parsePositiveInt64(raw)
	if !ok {
		return nil
	}
	out := uint64(val)
	return &out
}

func computeExpiresAtUnixMs(now time.Time, rawExpi json.RawMessage) *uint64 {
	expiSec, ok := parsePositiveInt64(rawExpi)
	if !ok {
		return nil
	}
	nowMs := now.UnixMilli()
	if nowMs < 0 {
		nowMs = 0
	}
	baseMs := uint64(nowMs)
	if uint64(expiSec) > (math.MaxUint64-baseMs)/1000 {
		maxVal := uint64(math.MaxUint64)
		return &maxVal
	}
	expMs := baseMs + uint64(expiSec)*1000
	return &expMs
}
