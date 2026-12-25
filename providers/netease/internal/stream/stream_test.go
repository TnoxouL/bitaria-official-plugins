package stream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

func dispatchResolveStream(t *testing.T, srv *rpc.Server, rawParams string) contract.JsonRpcResponse {
	t.Helper()
	req := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"track.resolve_stream","params":%s}`, rawParams)
	return srv.Dispatch(context.Background(), []byte(req))
}

func decodeResolvedStream(t *testing.T, resp contract.JsonRpcResponse) contract.ResolvedAudioStream {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("unexpected rpc error: code=%d message=%q", resp.Error.Code, resp.Error.Message)
	}
	var out contract.ResolvedAudioStream
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		t.Fatalf("unmarshal ResolvedAudioStream failed: %v (raw=%s)", err, string(resp.Result))
	}
	return out
}

func TestResolveStreamAllSixValidTiersExpiresMsHeadersAndExcludedTiers(t *testing.T) {
	fixedNow := time.UnixMilli(1766380000123)
	validTiers := []string{"standard", "higher", "exhigh", "lossless", "hires", "jymaster"}

	for _, tier := range validTiers {
		var capturedID, capturedLevel string
		var unblockCalls atomic.Int32

		svc := NewService(
			gateway.NewSessionCookieJar(),
			WithNowFunc(func() time.Time { return fixedNow }),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				capturedID = id
				capturedLevel = level
				payload := fmt.Sprintf(
					`{"code":200,"data":[{"id":%s,"url":" https://m8.music.126.net/audio/%s.flac ",`+
						`"br":1411200,"size":38912000,"type":"FLAC","encodeType":"FLAC",`+
						`"expi":1200,"freeTrialInfo":null}]}`,
					id,
					level,
				)
				return 200, []byte(payload), nil
			}),
			WithUnblockFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				unblockCalls.Add(1)
				return 200, []byte(`{"code":200,"data":[]}`), nil
			}),
		)

		srv := rpc.NewServer()
		svc.Register(srv)

		params := fmt.Sprintf(`{"id":"1958001","level":%q}`, tier)
		resp := dispatchResolveStream(t, srv, params)
		got := decodeResolvedStream(t, resp)

		if capturedID != "1958001" || capturedLevel != tier {
			t.Fatalf("tier %s: unexpected captured args id=%q level=%q", tier, capturedID, capturedLevel)
		}
		if unblockCalls.Load() != 0 {
			t.Fatalf("tier %s: expected unblock fetcher never called, got %d", tier, unblockCalls.Load())
		}
		wantURL := "https://m8.music.126.net/audio/" + tier + ".flac"
		if got.URL != wantURL {
			t.Fatalf("tier %s: expected URL %q, got %q", tier, wantURL, got.URL)
		}
		if got.ContainerHint == nil || *got.ContainerHint != "flac" {
			t.Fatalf("tier %s: expected container_hint=\"flac\", got %v", tier, got.ContainerHint)
		}
		if got.DeclaredBitrateBps == nil || *got.DeclaredBitrateBps != 1411200 {
			t.Fatalf("tier %s: expected declared_bitrate_bps=1411200, got %v", tier, got.DeclaredBitrateBps)
		}
		if got.SizeBytes == nil || *got.SizeBytes != 38912000 {
			t.Fatalf("tier %s: expected size_bytes=38912000, got %v", tier, got.SizeBytes)
		}
		wantExpiresMs := uint64(fixedNow.UnixMilli()) + 1200*1000
		if got.ExpiresAtUnixMs == nil || *got.ExpiresAtUnixMs != wantExpiresMs {
			t.Fatalf("tier %s: expected expires_at_unix_ms=%d, got %v", tier, wantExpiresMs, got.ExpiresAtUnixMs)
		}
		if got.OriginTag.Kind != "official_original" || got.OriginTag.StartMs != nil || got.OriginTag.EndMs != nil {
			t.Fatalf("tier %s: unexpected origin_tag: %+v", tier, got.OriginTag)
		}
		if len(got.Headers) < 2 {
			t.Fatalf("tier %s: expected non-empty headers slice with UA and Referer, got %+v", tier, got.Headers)
		}
		headerMap := make(map[string]string, len(got.Headers))
		for _, h := range got.Headers {
			headerMap[h.Name] = h.Value
		}
		if headerMap["Referer"] != "https://music.163.com/" || strings.TrimSpace(headerMap["User-Agent"]) == "" {
			t.Fatalf("tier %s: missing required Referer or User-Agent in headers: %+v", tier, got.Headers)
		}
		if !strings.Contains(string(resp.Result), `"headers":[`) {
			t.Fatalf("tier %s: expected headers serialized as JSON array, got %s", tier, string(resp.Result))
		}
		if !strings.Contains(string(resp.Result), `"expires_at_unix_ms":1766381200123`) {
			t.Fatalf("tier %s: expected exact expires_at_unix_ms in wire JSON, got %s", tier, string(resp.Result))
		}
	}

	srv := rpc.NewServer()
	var primaryCalls atomic.Int32
	svc := NewService(
		gateway.NewSessionCookieJar(),
		WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
			primaryCalls.Add(1)
			return 200, []byte(`{"code":200,"data":[]}`), nil
		}),
	)
	svc.Register(srv)

	for _, invalid := range []string{"unknown_tier", "spatial", ""} {
		params := fmt.Sprintf(`{"id":"1958001","level":%q}`, invalid)
		resp := dispatchResolveStream(t, srv, params)
		if resp.Error == nil || resp.Error.Code != contract.ErrCodeUnsupportedQualityTier {
			t.Fatalf("tier %q: expected error code %d (-32004), got %+v",
				invalid, contract.ErrCodeUnsupportedQualityTier, resp.Error)
		}
	}
	if primaryCalls.Load() != 0 {
		t.Fatalf("expected primary fetcher not called for unsupported tiers, got %d", primaryCalls.Load())
	}

	emptyIDResp := dispatchResolveStream(t, srv, `{"id":"   ","level":"lossless"}`)
	if emptyIDResp.Error == nil || emptyIDResp.Error.Code != contract.ErrCodeInvalidParams {
		t.Fatalf("expected ErrCodeInvalidParams (-32602) for empty id, got %+v", emptyIDResp.Error)
	}

	badParamsResp := dispatchResolveStream(t, srv, `"not-an-object"`)
	if badParamsResp.Error == nil || badParamsResp.Error.Code != contract.ErrCodeInvalidParams {
		t.Fatalf("expected ErrCodeInvalidParams (-32602) for non-object params, got %+v", badParamsResp.Error)
	}
}

func TestFreeTrialDetectionAndCopyrightPlaceholderInterception(t *testing.T) {
	fixedNow := time.UnixMilli(1766390000000)

	t.Run("30s_free_trial_preview_with_ms_window", func(t *testing.T) {
		svc := NewService(
			gateway.NewSessionCookieJar(),
			WithNowFunc(func() time.Time { return fixedNow }),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				body := `{"code":200,"data":[{"id":2001,"url":"https://m7.music.126.net/trial_clip.mp3",` +
					`"br":128000,"size":480000,"type":"","encodeType":"MP3","expi":600,` +
					`"freeTrialInfo":{"start":15,"end":45}}]}`
				return 200, []byte(body), nil
			}),
		)
		srv := rpc.NewServer()
		svc.Register(srv)

		resp := dispatchResolveStream(t, srv, `{"id":"2001","level":"lossless"}`)
		got := decodeResolvedStream(t, resp)

		if got.OriginTag.Kind != "free_trial_preview" {
			t.Fatalf("expected free_trial_preview, got %+v", got.OriginTag)
		}
		if got.OriginTag.StartMs == nil || *got.OriginTag.StartMs != 15000 {
			t.Fatalf("expected start_ms=15000, got %v", got.OriginTag.StartMs)
		}
		if got.OriginTag.EndMs == nil || *got.OriginTag.EndMs != 45000 {
			t.Fatalf("expected end_ms=45000, got %v", got.OriginTag.EndMs)
		}
		if got.ContainerHint == nil || *got.ContainerHint != "mp3" {
			t.Fatalf("expected fallback encodeType container_hint=\"mp3\", got %v", got.ContainerHint)
		}
		wire := string(resp.Result)
		if !strings.Contains(wire, `"origin_tag":{"kind":"free_trial_preview","start_ms":15000,"end_ms":45000}`) {
			t.Fatalf("unexpected origin_tag wire format: %s", wire)
		}
	})

	t.Run("zero_start_and_inverted_end_normalized", func(t *testing.T) {
		svc := NewService(
			gateway.NewSessionCookieJar(),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				body := `{"code":200,"data":[{"id":2002,"url":"https://m7.music.126.net/trial_zero.mp3",` +
					`"br":0,"size":0,"type":null,"encodeType":"","expi":0,` +
					`"freeTrialInfo":{"start":0,"end":30}}]}`
				return 200, []byte(body), nil
			}),
		)
		srv := rpc.NewServer()
		svc.Register(srv)

		resp := dispatchResolveStream(t, srv, `{"id":"2002","level":"exhigh"}`)
		got := decodeResolvedStream(t, resp)
		if got.ContainerHint != nil || got.DeclaredBitrateBps != nil ||
			got.SizeBytes != nil || got.ExpiresAtUnixMs != nil {
			t.Fatalf("expected nil optional metadata when zero/empty, got %+v", got)
		}
		wire := string(resp.Result)
		if !strings.Contains(wire, `"origin_tag":{"kind":"free_trial_preview","start_ms":0,"end_ms":30000}`) {
			t.Fatalf("expected explicit start_ms:0 on wire for Rust serde compatibility, got %s", wire)
		}

		svcInverted := NewService(
			gateway.NewSessionCookieJar(),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				body := `{"code":200,"data":[{"id":2003,"url":"https://m7.music.126.net/trial_inv.mp3",` +
					`"freeTrialInfo":{"start":40,"end":10}}]}`
				return 200, []byte(body), nil
			}),
		)
		outInv, err := svcInverted.ResolveStream(context.Background(), ResolveStreamParams{
			ID:    "2003",
			Level: "standard",
		})
		if err != nil {
			t.Fatalf("ResolveStream failed: %v", err)
		}
		if *outInv.OriginTag.StartMs != 40000 || *outInv.OriginTag.EndMs != 40000 {
			t.Fatalf("expected inverted end clamped to start (40000), got %+v", outInv.OriginTag)
		}
	})

	t.Run("copyright_placeholder_fake_audio_rejected_as_unavailable", func(t *testing.T) {
		fakeURLs := []string{
			"https://m8.music.126.net/202612221200/abc123/ymusic/resource/n2/73/84/3759149332.mp3",
			"https://m10.music.126.net/ymusic/resource/n2/73/84/3759149332.mp3?authSecret=xyz789",
			"https://cdn.example.net/custom/path/3759149332.MP3#fragment",
		}
		for _, fakeURL := range fakeURLs {
			if !IsCopyrightPlaceholderURL(fakeURL) {
				t.Fatalf("expected IsCopyrightPlaceholderURL(%q) == true", fakeURL)
			}
			svc := NewService(
				gateway.NewSessionCookieJar(),
				WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
					body := fmt.Sprintf(
						`{"code":200,"data":[{"id":3001,"url":%q,"br":128000,"size":102400,"type":"mp3"}]}`,
						fakeURL,
					)
					return 200, []byte(body), nil
				}),
			)
			srv := rpc.NewServer()
			svc.Register(srv)

			resp := dispatchResolveStream(t, srv, `{"id":"3001","level":"lossless"}`)
			if resp.Error == nil || resp.Error.Code != contract.ErrCodeStreamUnavailable {
				t.Fatalf("fakeURL %q: expected ErrCodeStreamUnavailable (-32005), got %+v", fakeURL, resp.Error)
			}
		}
	})
}

func TestAllowUnblockDefaultOffAndOptionalReplacementFallback(t *testing.T) {
	t.Run("default_off_never_triggers_unblock_for_grey_or_trial", func(t *testing.T) {
		var unblockCalls atomic.Int32
		svcGrey := NewService(
			gateway.NewSessionCookieJar(),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				return 200, []byte(`{"code":200,"data":[{"id":4001,"url":null,"br":0}]}`), nil
			}),
			WithUnblockFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				unblockCalls.Add(1)
				return 200, []byte(`{"code":200,"data":[{"url":"https://third.example.org/4001.flac"}]}`), nil
			}),
		)
		srvGrey := rpc.NewServer()
		svcGrey.Register(srvGrey)

		respOmitted := dispatchResolveStream(t, srvGrey, `{"id":"4001","level":"lossless"}`)
		if respOmitted.Error == nil || respOmitted.Error.Code != contract.ErrCodeStreamUnavailable {
			t.Fatalf("expected -32005 when allow_unblock omitted on grey track, got %+v", respOmitted.Error)
		}
		respFalse := dispatchResolveStream(t, srvGrey, `{"id":"4001","level":"lossless","allow_unblock":false}`)
		if respFalse.Error == nil || respFalse.Error.Code != contract.ErrCodeStreamUnavailable {
			t.Fatalf("expected -32005 when allow_unblock=false on grey track, got %+v", respFalse.Error)
		}

		svcTrial := NewService(
			gateway.NewSessionCookieJar(),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				body := `{"code":200,"data":[{"id":4002,"url":"https://m8.music.126.net/trial_4002.mp3",` +
					`"freeTrialInfo":{"start":0,"end":30}}]}`
				return 200, []byte(body), nil
			}),
			WithUnblockFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				unblockCalls.Add(1)
				return 200, []byte(`{"code":200,"data":[{"url":"https://third.example.org/4002.flac"}]}`), nil
			}),
		)
		srvTrial := rpc.NewServer()
		svcTrial.Register(srvTrial)

		respTrial := dispatchResolveStream(t, srvTrial, `{"id":"4002","level":"hires"}`)
		gotTrial := decodeResolvedStream(t, respTrial)
		if gotTrial.OriginTag.Kind != "free_trial_preview" {
			t.Fatalf("expected free_trial_preview when allow_unblock omitted, got %+v", gotTrial.OriginTag)
		}
		if unblockCalls.Load() != 0 {
			t.Fatalf("expected 0 unblock calls when allow_unblock is omitted/false, got %d", unblockCalls.Load())
		}
	})

	t.Run("explicit_allow_unblock_replaces_grey_and_trial_with_unblocked_tag", func(t *testing.T) {
		var unblockCalls atomic.Int32
		svc := NewService(
			gateway.NewSessionCookieJar(),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				if id == "5001" {
					return 200, []byte(`{"code":200,"data":[{"id":5001,"url":""}]}`), nil
				}
				if id == "5002" {
					body := `{"code":200,"data":[{"id":5002,"url":"https://m8.music.126.net/trial_5002.mp3",` +
						`"freeTrialInfo":{"start":0,"end":30}}]}`
					return 200, []byte(body), nil
				}
				body := `{"code":200,"data":[{"id":5003,"url":"https://m8.music.126.net/official_5003.flac",` +
					`"type":"flac","freeTrialInfo":null}]}`
				return 200, []byte(body), nil
			}),
			WithUnblockFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				unblockCalls.Add(1)
				body := fmt.Sprintf(
					`{"code":200,"data":[{"id":%s,"url":"https://unm.example.org/replaced_%s.flac",`+
						`"br":999000,"size":26500000,"type":"flac","freeTrialInfo":null}]}`,
					id,
					id,
				)
				return 200, []byte(body), nil
			}),
		)
		srv := rpc.NewServer()
		svc.Register(srv)

		respGrey := dispatchResolveStream(t, srv, `{"id":"5001","level":"lossless","allow_unblock":true}`)
		gotGrey := decodeResolvedStream(t, respGrey)
		if gotGrey.URL != "https://unm.example.org/replaced_5001.flac" {
			t.Fatalf("unexpected replaced grey URL: %s", gotGrey.URL)
		}
		if gotGrey.OriginTag.Kind != "unblocked_third_party_replacement" {
			t.Fatalf("expected unblocked_third_party_replacement for grey track, got %+v", gotGrey.OriginTag)
		}

		respTrial := dispatchResolveStream(t, srv, `{"id":"5002","level":"jymaster","allow_unblock":true}`)
		gotTrial := decodeResolvedStream(t, respTrial)
		if gotTrial.URL != "https://unm.example.org/replaced_5002.flac" {
			t.Fatalf("unexpected replaced trial URL: %s", gotTrial.URL)
		}
		if gotTrial.OriginTag.Kind != "unblocked_third_party_replacement" {
			t.Fatalf("expected unblocked_third_party_replacement for replaced trial, got %+v", gotTrial.OriginTag)
		}

		beforeOfficial := unblockCalls.Load()
		respOfficial := dispatchResolveStream(t, srv, `{"id":"5003","level":"lossless","allow_unblock":true}`)
		gotOfficial := decodeResolvedStream(t, respOfficial)
		if gotOfficial.OriginTag.Kind != "official_original" {
			t.Fatalf("expected official_original when primary succeeds, got %+v", gotOfficial.OriginTag)
		}
		if unblockCalls.Load() != beforeOfficial {
			t.Fatalf("expected official full stream not to trigger unblock fetcher")
		}
	})

	t.Run("unblock_failure_falls_back_to_primary_trial_or_unavailable", func(t *testing.T) {
		svcSameTrial := NewService(
			gateway.NewSessionCookieJar(),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				body := `{"code":200,"data":[{"id":6001,"url":"https://m8.music.126.net/same_trial.mp3",` +
					`"freeTrialInfo":{"start":10,"end":40}}]}`
				return 200, []byte(body), nil
			}),
			WithUnblockFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				body := `{"code":200,"data":[{"id":6001,"url":"https://m8.music.126.net/same_trial.mp3",` +
					`"freeTrialInfo":{"start":10,"end":40}}]}`
				return 200, []byte(body), nil
			}),
		)
		srvSameTrial := rpc.NewServer()
		svcSameTrial.Register(srvSameTrial)

		respFallback := dispatchResolveStream(t, srvSameTrial, `{"id":"6001","level":"lossless","allow_unblock":true}`)
		gotFallback := decodeResolvedStream(t, respFallback)
		if gotFallback.OriginTag.Kind != "free_trial_preview" ||
			*gotFallback.OriginTag.StartMs != 10000 ||
			*gotFallback.OriginTag.EndMs != 40000 {
			t.Fatalf("expected fallback to primary free_trial_preview, got %+v", gotFallback.OriginTag)
		}

		svcAllFail := NewService(
			gateway.NewSessionCookieJar(),
			WithPrimaryFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				return 200, []byte(`{"code":200,"data":[]}`), nil
			}),
			WithUnblockFetcher(func(ctx context.Context, id string, level string) (float64, []byte, error) {
				body := `{"code":200,"data":[{"id":6002,` +
					`"url":"https://m8.music.126.net/ymusic/resource/n2/73/84/3759149332.mp3"}]}`
				return 200, []byte(body), nil
			}),
		)
		srvAllFail := rpc.NewServer()
		svcAllFail.Register(srvAllFail)

		respFail := dispatchResolveStream(t, srvAllFail, `{"id":"6002","level":"lossless","allow_unblock":true}`)
		if respFail.Error == nil || respFail.Error.Code != contract.ErrCodeStreamUnavailable {
			t.Fatalf("expected -32005 when both primary and unblock fail, got %+v", respFail.Error)
		}
	})
}

func TestBaseURLHttpIntegrationAndUpstreamInspectorErrors(t *testing.T) {
	var hitV1, hitLegacy atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/weapi/song/enhance/player/url/v1":
			count := hitV1.Add(1)
			if count == 1 {
				_, _ = w.Write([]byte(`{"code":-462,"message":"risk control triggered"}`))
				return
			}
			if count == 2 {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<html>502 Bad Gateway</html>`))
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":7001,"url":null}]}`))
		case "/weapi/song/enhance/player/url", "/api/song/enhance/player/url":
			hitLegacy.Add(1)
			_, _ = w.Write([]byte(
				`{"code":200,"data":[{"id":7001,"url":"https://unm.example.org/http_7001.flac",` +
					`"br":999000,"size":12345678,"type":"flac","expi":900,"freeTrialInfo":null}]}`,
			))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	jar := gateway.NewSessionCookieJar()
	_ = jar.ImportCookieSnapshot("MUSIC_U=test_session_cookie")
	svc := NewService(
		jar,
		WithBaseURL(ts.URL),
		WithNowFunc(func() time.Time { return time.UnixMilli(1766400000000) }),
	)
	srv := rpc.NewServer()
	RegisterHandlers(srv, jar)
	svc.Register(srv)

	rateResp := dispatchResolveStream(t, srv, `{"id":"7001","level":"lossless"}`)
	if rateResp.Error == nil || rateResp.Error.Code != contract.ErrCodeRateLimited {
		t.Fatalf("expected ErrCodeRateLimited (-32002), got %+v", rateResp.Error)
	}

	htmlResp := dispatchResolveStream(t, srv, `{"id":"7001","level":"lossless"}`)
	if htmlResp.Error == nil || htmlResp.Error.Code != contract.ErrCodeUpstreamInvalidResponse {
		t.Fatalf("expected ErrCodeUpstreamInvalidResponse (-32003) on HTML 502, got %+v", htmlResp.Error)
	}

	unblockResp := dispatchResolveStream(t, srv, `{"id":"7001","level":"lossless","allow_unblock":true}`)
	got := decodeResolvedStream(t, unblockResp)
	if got.URL != "https://unm.example.org/http_7001.flac" ||
		got.OriginTag.Kind != "unblocked_third_party_replacement" {
		t.Fatalf("unexpected http baseURL unblock result: %+v", got)
	}
	if hitV1.Load() != 3 || hitLegacy.Load() != 1 {
		t.Fatalf("unexpected upstream hit counts: v1=%d legacy=%d", hitV1.Load(), hitLegacy.Load())
	}
}
