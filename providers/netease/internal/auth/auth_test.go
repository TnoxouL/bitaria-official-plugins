package auth

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
	"github.com/go-musicfox/netease-music/util"
)

func assertValidWeapiForm(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Method != http.MethodPost {
		t.Fatalf("expected POST request, got %s", r.Method)
	}
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		t.Fatalf("expected form-urlencoded content-type, got %q", ct)
	}
	if err := r.ParseForm(); err != nil {
		t.Fatalf("parse form failed: %v", err)
	}
	paramsVal := r.PostForm.Get("params")
	encSecKeyVal := r.PostForm.Get("encSecKey")
	if paramsVal == "" || encSecKeyVal == "" {
		t.Fatalf("missing weapi encrypted fields: params=%q encSecKey=%q", paramsVal, encSecKeyVal)
	}
	decodedParams, err := base64.StdEncoding.DecodeString(paramsVal)
	if err != nil || len(decodedParams) == 0 {
		t.Fatalf("weapi params not valid base64: err=%v len=%d", err, len(decodedParams))
	}
	decodedKey, err := hex.DecodeString(encSecKeyVal)
	if err != nil || len(decodedKey) == 0 {
		t.Fatalf("weapi encSecKey not valid hex: err=%v len=%d", err, len(decodedKey))
	}
}

func dispatchRPC(t *testing.T, srv *rpc.Server, id uint64, method string, params string) contract.JsonRpcResponse {
	t.Helper()
	rawReq := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params)
	return srv.Dispatch(context.Background(), []byte(rawReq))
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url %q failed: %v", raw, err)
	}
	return u
}

func cookieMap(cookies []*http.Cookie) map[string]string {
	out := make(map[string]string, len(cookies))
	for _, c := range cookies {
		out[c.Name] = c.Value
	}
	return out
}

func TestQrCreateGeneratesChainIDTicketAndSurvivesMalformed502HTML(t *testing.T) {
	jar := gateway.NewSessionCookieJar()
	expectedDeviceID := util.CheckSDeviceId(jar)
	if expectedDeviceID == "" {
		t.Fatalf("expected non-empty initial sDeviceId in SessionCookieJar")
	}

	var mode atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/weapi/login/qrcode/unikey" {
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		assertValidWeapiForm(t, r)
		devCookie, err := r.Cookie("sDeviceId")
		if err != nil || devCookie.Value != expectedDeviceID {
			t.Errorf("expected sDeviceId cookie %q on request, got %v (err=%v)", expectedDeviceID, devCookie, err)
		}

		switch mode.Load() {
		case 0:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"unikey":"uk_top_level_001"}`))
		case 1:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"data":{"unikey":"uk_nested_002"}}`))
		case 2:
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>502 Bad Gateway</html>"))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200}`))
		}
	}))
	defer ts.Close()

	srv := rpc.NewServer()
	svc := NewService(jar, WithBaseURL(ts.URL), WithHTTPClient(ts.Client()))
	svc.Register(srv)

	resp1 := dispatchRPC(t, srv, 1, "auth.qr_create", `{}`)
	if resp1.Error != nil {
		t.Fatalf("auth.qr_create failed: %+v", resp1.Error)
	}
	var ticket1 contract.QrLoginTicket
	if err := json.Unmarshal(resp1.Result, &ticket1); err != nil {
		t.Fatalf("unmarshal QrLoginTicket failed: %v", err)
	}
	if ticket1.UniKey != "uk_top_level_001" {
		t.Fatalf("expected unikey uk_top_level_001, got %q", ticket1.UniKey)
	}
	parsedQR, err := url.Parse(ticket1.QrURL)
	if err != nil {
		t.Fatalf("invalid qr_url %q: %v", ticket1.QrURL, err)
	}
	if parsedQR.Query().Get("codekey") != "uk_top_level_001" {
		t.Fatalf("expected codekey query param uk_top_level_001, got %q", ticket1.QrURL)
	}
	chainID := parsedQR.Query().Get("chainId")
	expectedPrefix := "v1_" + expectedDeviceID + "_web_login_"
	if !strings.HasPrefix(chainID, expectedPrefix) {
		t.Fatalf("expected chainId prefix %q, got %q", expectedPrefix, chainID)
	}

	mode.Store(1)
	resp2 := dispatchRPC(t, srv, 2, "auth.qr_create", `{}`)
	if resp2.Error != nil {
		t.Fatalf("nested unikey auth.qr_create failed: %+v", resp2.Error)
	}
	var ticket2 contract.QrLoginTicket
	if err := json.Unmarshal(resp2.Result, &ticket2); err != nil || ticket2.UniKey != "uk_nested_002" {
		t.Fatalf("unexpected nested ticket: %+v err=%v", ticket2, err)
	}

	mode.Store(2)
	resp502 := dispatchRPC(t, srv, 3, "auth.qr_create", `{}`)
	if resp502.Error == nil {
		t.Fatalf("expected structured JSON-RPC error on 502 HTML, got result %s", string(resp502.Result))
	}
	if resp502.Error.Code != contract.ErrCodeUpstreamInvalidResponse {
		t.Fatalf("expected error code -32003, got %d (%s)", resp502.Error.Code, resp502.Error.Message)
	}

	mode.Store(3)
	respMissing := dispatchRPC(t, srv, 4, "auth.qr_create", `{}`)
	if respMissing.Error == nil || respMissing.Error.Code != contract.ErrCodeUpstreamInvalidResponse {
		t.Fatalf("expected -32003 when unikey missing, got %+v", respMissing)
	}
}

func TestQrPollCovers800To803AndPersistsCookiesIntoJar(t *testing.T) {
	jar := gateway.NewSessionCookieJar()
	initialDevID := util.CheckSDeviceId(jar)

	var step atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/weapi/login/qrcode/client/login" {
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		assertValidWeapiForm(t, r)
		w.Header().Set("Content-Type", "application/json")

		switch step.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"code":800,"message":"二维码不存在或已过期"}`))
		case 1:
			_, _ = w.Write([]byte(`{"code":801,"message":"等待扫码"}`))
		case 2:
			_, _ = w.Write([]byte(`{"code":802,"message":"授权中","nickname":"VinylListener"}`))
		case 3:
			http.SetCookie(w, &http.Cookie{
				Name:  "MUSIC_U",
				Value: "vip_music_u_803_token",
				Path:  "/",
			})
			http.SetCookie(w, &http.Cookie{
				Name:  "__csrf",
				Value: "csrf_803_token",
				Path:  "/",
			})
			_, _ = w.Write([]byte(`{"code":803,"message":"授权登陆成功","cookie":"NMTID=nmt_body_803; Path=/; HttpOnly"}`))
		}
	}))
	defer ts.Close()

	srv := rpc.NewServer()
	svc := NewService(jar, WithBaseURL(ts.URL), WithHTTPClient(ts.Client()))
	svc.Register(srv)

	emptyResp := dispatchRPC(t, srv, 10, "auth.qr_poll", `{"unikey":"   "}`)
	if emptyResp.Error == nil || emptyResp.Error.Code != contract.ErrCodeInvalidParams {
		t.Fatalf("expected InvalidParams for blank unikey, got %+v", emptyResp)
	}

	step.Store(0)
	r800 := dispatchRPC(t, srv, 11, "auth.qr_poll", `{"unikey":"uk_test"}`)
	if r800.Error != nil {
		t.Fatalf("800 poll unexpected error: %+v", r800.Error)
	}
	if string(r800.Result) != `{"status":"expired"}` {
		t.Fatalf("unexpected 800 wire json: %s", string(r800.Result))
	}

	step.Store(1)
	r801 := dispatchRPC(t, srv, 12, "auth.qr_poll", `{"unikey":"uk_test"}`)
	if r801.Error != nil {
		t.Fatalf("801 poll unexpected error: %+v", r801.Error)
	}
	if string(r801.Result) != `{"status":"waiting_scan"}` {
		t.Fatalf("unexpected 801 wire json: %s", string(r801.Result))
	}

	step.Store(2)
	r802 := dispatchRPC(t, srv, 13, "auth.qr_poll", `{"unikey":"uk_test"}`)
	if r802.Error != nil {
		t.Fatalf("802 poll unexpected error: %+v", r802.Error)
	}
	var state802 contract.QrPollState
	if err := json.Unmarshal(r802.Result, &state802); err != nil {
		t.Fatalf("unmarshal 802 state failed: %v", err)
	}
	if state802.Status != "waiting_confirm" || state802.Nickname == nil || *state802.Nickname != "VinylListener" {
		t.Fatalf("unexpected 802 state: %+v", state802)
	}

	step.Store(3)
	r803 := dispatchRPC(t, srv, 14, "auth.qr_poll", `{"unikey":"uk_test"}`)
	if r803.Error != nil {
		t.Fatalf("803 poll unexpected error: %+v", r803.Error)
	}
	var state803 contract.QrPollState
	if err := json.Unmarshal(r803.Result, &state803); err != nil {
		t.Fatalf("unmarshal 803 state failed: %v", err)
	}
	if state803.Status != "authorized" || state803.CookieSnapshot == nil {
		t.Fatalf("unexpected 803 state: %+v", state803)
	}
	snap := *state803.CookieSnapshot
	for _, wantPair := range []string{
		"MUSIC_U=vip_music_u_803_token",
		"__csrf=csrf_803_token",
		"NMTID=nmt_body_803",
		"sDeviceId=" + initialDevID,
	} {
		if !strings.Contains(snap, wantPair) {
			t.Fatalf("803 cookie_snapshot missing %q, got %q", wantPair, snap)
		}
	}

	neteaseCookies := cookieMap(jar.Cookies(mustParseURL(t, "https://music.163.com")))
	if neteaseCookies["MUSIC_U"] != "vip_music_u_803_token" {
		t.Fatalf("expected MUSIC_U persisted on music.163.com domain, got %v", neteaseCookies)
	}
	if neteaseCookies["__csrf"] != "csrf_803_token" {
		t.Fatalf("expected __csrf persisted on music.163.com domain, got %v", neteaseCookies)
	}
}

func TestStatusRefreshAndLogoutSessionLifecycle(t *testing.T) {
	jar := gateway.NewSessionCookieJar()
	initialDevID := util.CheckSDeviceId(jar)

	var statusStage atomic.Int32
	var logoutCalls atomic.Int32

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertValidWeapiForm(t, r)
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/weapi/nuser/account/get":
			switch statusStage.Load() {
			case 0:
				_, _ = w.Write([]byte(`{"code":200,"account":null,"profile":null}`))
			case 1:
				_, _ = w.Write([]byte(`{"code":200,"account":{"id":0},"profile":{"userId":0,"nickname":""}}`))
			case 2:
				_, _ = w.Write([]byte(`{
					"code": 200,
					"account": {"id": 8848001, "vipType": 11, "anonimousUser": false},
					"profile": {
						"userId": 8848001,
						"nickname": "StudioMaster",
						"avatarUrl": "https://p1.music.126.net/avatar.jpg",
						"vipType": 0
					}
				}`))
			}
		case "/weapi/login/token/refresh":
			c, err := r.Cookie("MUSIC_U")
			if err != nil || c.Value == "" {
				_, _ = w.Write([]byte(`{"code":301,"msg":"need login"}`))
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:  "MUSIC_U",
				Value: "refreshed_music_u_999",
				Path:  "/",
			})
			http.SetCookie(w, &http.Cookie{
				Name:  "__csrf",
				Value: "refreshed_csrf_999",
				Path:  "/",
			})
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/weapi/logout":
			logoutCalls.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>upstream logout failed</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	srv := rpc.NewServer()
	svc := NewService(jar, WithBaseURL(ts.URL), WithHTTPClient(ts.Client()))
	svc.Register(srv)

	statusStage.Store(0)
	s0 := dispatchRPC(t, srv, 20, "auth.status", `{}`)
	if s0.Error != nil {
		t.Fatalf("status null profile error: %+v", s0.Error)
	}
	var st0 contract.AuthSessionStatus
	if err := json.Unmarshal(s0.Result, &st0); err != nil {
		t.Fatalf("unmarshal status 0 failed: %v", err)
	}
	if st0.LoggedIn || st0.UserID != nil || st0.Nickname != nil || st0.VipType != nil {
		t.Fatalf("expected logged_in=false with nil pointers for null profile, got %+v", st0)
	}

	statusStage.Store(1)
	s1 := dispatchRPC(t, srv, 21, "auth.status", `{}`)
	if s1.Error != nil {
		t.Fatalf("status userId=0 error: %+v", s1.Error)
	}
	var st1 contract.AuthSessionStatus
	if err := json.Unmarshal(s1.Result, &st1); err != nil || st1.LoggedIn {
		t.Fatalf("expected logged_in=false for userId=0, got %+v err=%v", st1, err)
	}

	unauthRefresh := dispatchRPC(t, srv, 22, "auth.refresh", `{}`)
	if unauthRefresh.Error == nil || unauthRefresh.Error.Code != contract.ErrCodeNeedLogin {
		t.Fatalf("expected NeedLogin (-32001) on unauthenticated refresh, got %+v", unauthRefresh)
	}

	if err := jar.ImportCookieSnapshot("MUSIC_U=initial_music_u; __csrf=initial_csrf"); err != nil {
		t.Fatalf("ImportCookieSnapshot failed: %v", err)
	}

	statusStage.Store(2)
	s2 := dispatchRPC(t, srv, 23, "auth.status", `{}`)
	if s2.Error != nil {
		t.Fatalf("authenticated status failed: %+v", s2.Error)
	}
	var st2 contract.AuthSessionStatus
	if err := json.Unmarshal(s2.Result, &st2); err != nil {
		t.Fatalf("unmarshal authenticated status failed: %v", err)
	}
	if !st2.LoggedIn || st2.UserID == nil || *st2.UserID != 8848001 {
		t.Fatalf("unexpected logged_in or user_id: %+v", st2)
	}
	if st2.Nickname == nil || *st2.Nickname != "StudioMaster" {
		t.Fatalf("unexpected nickname: %+v", st2)
	}
	if st2.AvatarURL == nil || *st2.AvatarURL != "https://p1.music.126.net/avatar.jpg" {
		t.Fatalf("unexpected avatar_url: %+v", st2)
	}
	if st2.VipType == nil || *st2.VipType != 11 {
		t.Fatalf("expected vip_type=11 fallback from account.vipType, got %+v", st2.VipType)
	}

	refResp := dispatchRPC(t, srv, 24, "auth.refresh", `{}`)
	if refResp.Error != nil {
		t.Fatalf("auth.refresh failed: %+v", refResp.Error)
	}
	var refOut RefreshResult
	if err := json.Unmarshal(refResp.Result, &refOut); err != nil {
		t.Fatalf("unmarshal RefreshResult failed: %v", err)
	}
	if !strings.Contains(refOut.CookieSnapshot, "MUSIC_U=refreshed_music_u_999") ||
		!strings.Contains(refOut.CookieSnapshot, "__csrf=refreshed_csrf_999") {
		t.Fatalf("refresh snapshot missing updated tokens: %q", refOut.CookieSnapshot)
	}

	logoutResp := dispatchRPC(t, srv, 25, "auth.logout", `{}`)
	if logoutResp.Error != nil {
		t.Fatalf("auth.logout failed: %+v", logoutResp.Error)
	}
	var logoutOut LogoutResult
	if err := json.Unmarshal(logoutResp.Result, &logoutOut); err != nil || !logoutOut.Ok {
		t.Fatalf("unexpected LogoutResult: %+v err=%v", logoutOut, err)
	}
	if logoutCalls.Load() != 1 {
		t.Fatalf("expected upstream /weapi/logout called once when logged in, got %d", logoutCalls.Load())
	}

	afterLogout := cookieMap(jar.Cookies(mustParseURL(t, "https://music.163.com")))
	if _, hasMusicU := afterLogout["MUSIC_U"]; hasMusicU {
		t.Fatalf("expected MUSIC_U cleared after logout, got %v", afterLogout)
	}
	if _, hasCsrf := afterLogout["__csrf"]; hasCsrf {
		t.Fatalf("expected __csrf cleared after logout, got %v", afterLogout)
	}
	if afterLogout["sDeviceId"] != initialDevID {
		t.Fatalf("expected sDeviceId=%q preserved after logout, got %v", initialDevID, afterLogout)
	}

	secondLogout := dispatchRPC(t, srv, 26, "auth.logout", `{}`)
	if secondLogout.Error != nil {
		t.Fatalf("second auth.logout failed: %+v", secondLogout.Error)
	}
	if logoutCalls.Load() != 1 {
		t.Fatalf("expected no upstream logout call when already logged out, got %d", logoutCalls.Load())
	}
}

func TestRegisterHandlersEntrypointWiresAllAuthMethods(t *testing.T) {
	srv := rpc.NewServer()
	jar := gateway.NewSessionCookieJar()
	RegisterHandlers(srv, jar)

	badPoll := dispatchRPC(t, srv, 30, "auth.qr_poll", `{}`)
	if badPoll.Error == nil || badPoll.Error.Code != contract.ErrCodeInvalidParams {
		t.Fatalf("expected InvalidParams from registered auth.qr_poll, got %+v", badPoll)
	}

	logoutResp := dispatchRPC(t, srv, 31, "auth.logout", `{}`)
	if logoutResp.Error != nil {
		t.Fatalf("expected registered auth.logout to succeed offline when unauthenticated, got %+v", logoutResp.Error)
	}
}
