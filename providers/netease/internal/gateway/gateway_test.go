package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/rpc"
	"github.com/go-musicfox/netease-music/util"
)

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url %q failed: %v", raw, err)
	}
	return u
}

func cookieValueMap(cookies []*http.Cookie) map[string]string {
	out := make(map[string]string, len(cookies))
	for _, c := range cookies {
		out[c.Name] = c.Value
	}
	return out
}

func TestInitGlobalJarInjectsIntoNeteaseUtilWithSDeviceID(t *testing.T) {
	jar := InitGlobalJar()
	if jar == nil {
		t.Fatalf("InitGlobalJar returned nil")
	}
	global := util.GetGlobalCookieJar()
	if global != http.CookieJar(jar) {
		t.Fatalf("expected util.GetGlobalCookieJar() to return injected SessionCookieJar")
	}
	devID := util.CheckSDeviceId(jar)
	if strings.TrimSpace(devID) == "" {
		t.Fatalf("expected non-empty sDeviceId injected into global jar")
	}
	if InitGlobalJar() != jar {
		t.Fatalf("expected InitGlobalJar to be idempotent singleton")
	}
}

func TestSessionCookieJarSnapshotRoundTripCrossDomainAndClear(t *testing.T) {
	jar := NewSessionCookieJar()
	initialDevID := util.CheckSDeviceId(jar)
	if initialDevID == "" {
		t.Fatalf("expected initial sDeviceId on new SessionCookieJar")
	}

	rawInput := "MUSIC_U=vip_token_abc123; __csrf=csrf_xyz789; NMTID=nmt_001"
	if err := jar.ImportCookieSnapshot(rawInput); err != nil {
		t.Fatalf("ImportCookieSnapshot failed: %v", err)
	}

	domains := []string{
		"https://music.163.com",
		"https://interface.music.163.com",
		"https://interface3.music.163.com",
	}
	for _, d := range domains {
		got := cookieValueMap(jar.Cookies(mustParseURL(t, d)))
		if got["MUSIC_U"] != "vip_token_abc123" {
			t.Fatalf("domain %s missing MUSIC_U, got %v", d, got)
		}
		if got["__csrf"] != "csrf_xyz789" {
			t.Fatalf("domain %s missing __csrf, got %v", d, got)
		}
		if got["NMTID"] != "nmt_001" {
			t.Fatalf("domain %s missing NMTID, got %v", d, got)
		}
		if got["sDeviceId"] != initialDevID {
			t.Fatalf("domain %s missing sDeviceId=%s, got %v", d, initialDevID, got)
		}
	}

	snap1 := jar.ExportCookieSnapshot()
	if !strings.Contains(snap1, "MUSIC_U=vip_token_abc123") || !strings.Contains(snap1, "sDeviceId="+initialDevID) {
		t.Fatalf("unexpected exported snapshot: %s", snap1)
	}

	jar2 := NewSessionCookieJar()
	if err := jar2.ImportCookieSnapshot(snap1); err != nil {
		t.Fatalf("re-import snapshot into jar2 failed: %v", err)
	}
	snap2 := jar2.ExportCookieSnapshot()
	if snap1 != snap2 {
		t.Fatalf("snapshot round-trip not idempotent:\nsnap1=%s\nsnap2=%s", snap1, snap2)
	}

	if err := jar.ImportCookieSnapshot(snap1); err != nil {
		t.Fatalf("re-import snapshot into same jar failed: %v", err)
	}
	if snap3 := jar.ExportCookieSnapshot(); snap3 != snap1 {
		t.Fatalf("same-jar re-import altered snapshot:\nsnap1=%s\nsnap3=%s", snap1, snap3)
	}

	jar.Clear()
	for _, d := range domains {
		got := cookieValueMap(jar.Cookies(mustParseURL(t, d)))
		if _, exists := got["MUSIC_U"]; exists {
			t.Fatalf("expected MUSIC_U cleared on %s, got %v", d, got)
		}
		if _, exists := got["__csrf"]; exists {
			t.Fatalf("expected __csrf cleared on %s, got %v", d, got)
		}
		if got["sDeviceId"] != initialDevID {
			t.Fatalf("expected sDeviceId=%s preserved after Clear on %s, got %v", initialDevID, d, got)
		}
	}

	jsonSnap := `[{"name":"MUSIC_U","value":"from_json_arr"},{"name":"__csrf","value":"csrf_arr"}]`
	if err := jar.ImportCookieSnapshot(jsonSnap); err != nil {
		t.Fatalf("ImportCookieSnapshot JSON array failed: %v", err)
	}
	afterJSON := cookieValueMap(jar.Cookies(mustParseURL(t, "https://interface.music.163.com")))
	if afterJSON["MUSIC_U"] != "from_json_arr" || afterJSON["__csrf"] != "csrf_arr" {
		t.Fatalf("unexpected cookies after JSON array import: %v", afterJSON)
	}
}

func TestRegisterCookieHandlersOnRpcServer(t *testing.T) {
	srv := rpc.NewServer()
	jar := NewSessionCookieJar()
	RegisterCookieHandlers(srv, jar)

	importReq := `{"jsonrpc":"2.0","id":10,"method":"auth.import_cookies",` +
		`"params":{"cookie_snapshot":"MUSIC_U=rpc_tok; __csrf=rpc_csrf"}}`
	importResp := srv.Dispatch(context.Background(), []byte(importReq))
	if importResp.Error != nil {
		t.Fatalf("auth.import_cookies failed: %+v", importResp.Error)
	}
	var importOut ImportCookiesResult
	if err := json.Unmarshal(importResp.Result, &importOut); err != nil || !importOut.Ok {
		t.Fatalf("unexpected auth.import_cookies result: %s err=%v", string(importResp.Result), err)
	}

	exportReq := `{"jsonrpc":"2.0","id":11,"method":"auth.export_cookies","params":{}}`
	exportResp := srv.Dispatch(context.Background(), []byte(exportReq))
	if exportResp.Error != nil {
		t.Fatalf("auth.export_cookies failed: %+v", exportResp.Error)
	}
	var exportOut ExportCookiesResult
	if err := json.Unmarshal(exportResp.Result, &exportOut); err != nil {
		t.Fatalf("unmarshal auth.export_cookies failed: %v", err)
	}
	if !strings.Contains(exportOut.CookieSnapshot, "MUSIC_U=rpc_tok") {
		t.Fatalf("exported snapshot missing MUSIC_U=rpc_tok: %q", exportOut.CookieSnapshot)
	}

	altReq := `{"jsonrpc":"2.0","id":12,"method":"auth.import_cookies","params":{"cookies":"MUSIC_U=alt_tok"}}`
	altResp := srv.Dispatch(context.Background(), []byte(altReq))
	if altResp.Error != nil {
		t.Fatalf("compat cookies field failed: %+v", altResp.Error)
	}

	strReq := `{"jsonrpc":"2.0","id":13,"method":"auth.import_cookies","params":"MUSIC_U=str_tok"}`
	strResp := srv.Dispatch(context.Background(), []byte(strReq))
	if strResp.Error != nil {
		t.Fatalf("raw string cookie param failed: %+v", strResp.Error)
	}

	badReq := `{"jsonrpc":"2.0","id":14,"method":"auth.import_cookies","params":123}`
	badResp := srv.Dispatch(context.Background(), []byte(badReq))
	if badResp.Error == nil || badResp.Error.Code != contract.ErrCodeInvalidParams {
		t.Fatalf("expected InvalidParams for numeric params, got %+v", badResp)
	}

	var wg sync.WaitGroup
	target := mustParseURL(t, "https://music.163.com")
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = jar.ImportCookieSnapshot("MUSIC_U=concurrent_tok; __csrf=concurrent_csrf")
			_ = jar.Cookies(target)
			_ = jar.ExportCookieSnapshot()
		}(i)
	}
	wg.Wait()
}

func assertRpcErrorCode(t *testing.T, err error, wantCode int) *rpc.RpcError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected RpcError with code %d, got nil", wantCode)
	}
	var rpcErr *rpc.RpcError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		t.Fatalf("expected *rpc.RpcError, got %T (%v)", err, err)
	}
	if rpcErr.Code != wantCode {
		t.Fatalf("expected error code %d, got %d (msg=%q)", wantCode, rpcErr.Code, rpcErr.Message)
	}
	return rpcErr
}

func TestInspectUpstreamResponseAntiSpoofAndCodeMapping(t *testing.T) {
	errHtml := InspectUpstreamResponse(200, []byte("<html>502 Bad Gateway</html>"))
	assertRpcErrorCode(t, errHtml, contract.ErrCodeUpstreamInvalidResponse)

	errNoCode := InspectUpstreamResponse(200, []byte(`{"message":"missing root code"}`))
	assertRpcErrorCode(t, errNoCode, contract.ErrCodeUpstreamInvalidResponse)

	errStringCode := InspectUpstreamResponse(200, []byte(`{"code":"200"}`))
	assertRpcErrorCode(t, errStringCode, contract.ErrCodeUpstreamInvalidResponse)

	for _, loginCode := range []int{301, 302, 20001} {
		body := []byte(`{"code":` + jsonNumber(loginCode) + `,"msg":"need login"}`)
		assertRpcErrorCode(t, InspectUpstreamResponse(200, body), contract.ErrCodeNeedLogin)
		assertRpcErrorCode(
			t,
			InspectUpstreamResponse(float64(loginCode), []byte(`{"code":200}`)),
			contract.ErrCodeNeedLogin,
		)
	}

	for _, riskCode := range []int{-462, -460} {
		body := []byte(`{"code":` + jsonNumber(riskCode) + `,"message":"cheating or rate limited"}`)
		assertRpcErrorCode(t, InspectUpstreamResponse(200, body), contract.ErrCodeRateLimited)
		assertRpcErrorCode(
			t,
			InspectUpstreamResponse(float64(riskCode), []byte(`{"code":200}`)),
			contract.ErrCodeRateLimited,
		)
	}

	if err := InspectUpstreamResponse(200, []byte(`{"code":200,"data":{"ok":true}}`)); err != nil {
		t.Fatalf("expected valid 200 response to pass, got %v", err)
	}

	qrBody := []byte(`{"code":802,"message":"授权中","nickname":"Audiophile"}`)
	if err := InspectUpstreamResponseAllowing(802, qrBody, 800, 801, 802, 803); err != nil {
		t.Fatalf("expected allowed QR code 802 to pass, got %v", err)
	}
	code, err := InspectAndExtractCode(802, qrBody, 800, 801, 802, 803)
	if err != nil || code != 802 {
		t.Fatalf("expected extracted code 802, got code=%d err=%v", code, err)
	}

	otherErr := InspectUpstreamResponse(520, []byte(`{"code":520,"msg":"upstream gateway busy"}`))
	rpcOther := assertRpcErrorCode(t, otherErr, contract.ErrCodeUpstreamInvalidResponse)
	if !strings.Contains(rpcOther.Message, "upstream gateway busy") {
		t.Fatalf("expected upstream msg preserved in RpcError, got %q", rpcOther.Message)
	}

	if got := ParseStringField(qrBody, "nickname"); got != "Audiophile" {
		t.Fatalf("expected ParseStringField Audiophile, got %q", got)
	}
	sample := []byte(`{"code":200,"data":{"id":987654,"vip":true}}`)
	if id, ok := ParseInt64Field(sample, "data", "id"); !ok || id != 987654 {
		t.Fatalf("expected ParseInt64Field 987654, got %d ok=%v", id, ok)
	}
	if vip, ok := ParseBoolField(sample, "data", "vip"); !ok || !vip {
		t.Fatalf("expected ParseBoolField true, got %v ok=%v", vip, ok)
	}
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
