package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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
	defaultUpstreamBaseURL = "https://music.163.com"
	defaultQRLoginBaseURL  = "http://music.163.com"
	defaultHTTPTimeout     = 15 * time.Second
	maxUpstreamBodyBytes   = 8 * 1024 * 1024
	desktopUserAgent       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 Edg/124.0.0.0"

	pathQrUnikey            = "/weapi/login/qrcode/unikey"
	pathQrClientPoll        = "/weapi/login/qrcode/client/login"
	pathAccountGet          = "/weapi/nuser/account/get"
	pathTokenRefresh        = "/weapi/login/token/refresh"
	pathLogout              = "/weapi/logout"
	pathDailyTask           = "/weapi/point/dailyTask"
	pathYunbeiUserInfo      = "/weapi/v1/user/info"
	pathYunbeiTodayGet      = "/weapi/point/today/get"
	pathYunbeiPointmallSign = "/weapi/pointmall/user/sign"
	pathVipInfoFront        = "/weapi/music-vip-membership/front/vip/info"
	pathVipSign             = "/weapi/vip-center-bff/task/sign"
	pathVipCheckinDetail    = "/weapi/vipnewcenter/app/level/user/checkin/history/detail"
	pathVipTaskReward       = "/weapi/vipnewcenter/app/level/task/reward/get"
)

var canonicalNeteaseOrigin = mustParseOrigin(defaultUpstreamBaseURL)

type Option func(*Service)

func WithBaseURL(baseURL string) Option {
	return func(s *Service) {
		trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if trimmed != "" {
			s.baseURL = trimmed
		}
	}
}

func WithHTTPClient(client *http.Client) Option {
	return func(s *Service) {
		if client != nil {
			s.customClient = client
		}
	}
}

type QrPollParams struct {
	UniKey string `json:"unikey"`
}

type RefreshResult struct {
	CookieSnapshot string `json:"cookie_snapshot"`
}

type LogoutResult struct {
	Ok bool `json:"ok"`
}

type DailySigninResult struct {
	Ok            bool   `json:"ok"`
	AlreadySigned bool   `json:"already_signed"`
	Points        int    `json:"points"`
	VipSigned     bool   `json:"vip_signed"`
	Message       string `json:"message"`
}

type cachedVipBadge struct {
	userID     int64
	staticURL  string
	dynamicURL string
	label      string
	fetchedAt  time.Time
}

type Service struct {
	jar          *gateway.SessionCookieJar
	baseURL      string
	client       *http.Client
	customClient *http.Client
	vipMu        sync.Mutex
	vipCache     *cachedVipBadge
}

func NewService(jar *gateway.SessionCookieJar, opts ...Option) *Service {
	targetJar := jar
	if targetJar == nil {
		targetJar = gateway.InitGlobalJar()
	}
	svc := &Service{
		jar:     targetJar,
		baseURL: defaultUpstreamBaseURL,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	timeout := util.HTTPClientTimeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	if svc.customClient != nil {
		cloned := *svc.customClient
		if cloned.Jar == nil {
			cloned.Jar = targetJar
		}
		if cloned.Timeout <= 0 {
			cloned.Timeout = timeout
		}
		svc.client = &cloned
	} else {
		svc.client = &http.Client{
			Jar:     targetJar,
			Timeout: timeout,
		}
	}
	return svc
}

func RegisterHandlers(srv *rpc.Server, jar *gateway.SessionCookieJar) {
	NewService(jar).Register(srv)
}

func (s *Service) Register(srv *rpc.Server) {
	if srv == nil || s == nil {
		return
	}
	srv.Register("auth.qr_create", func(ctx context.Context, params json.RawMessage) (any, error) {
		if err := validateObjectOrEmptyParams(params); err != nil {
			return nil, err
		}
		return s.QrCreate(ctx)
	})

	srv.Register("auth.qr_poll", func(ctx context.Context, params json.RawMessage) (any, error) {
		unikey, err := decodeQrPollParams(params)
		if err != nil {
			return nil, err
		}
		return s.QrPoll(ctx, unikey)
	})

	srv.Register("auth.status", func(ctx context.Context, params json.RawMessage) (any, error) {
		if err := validateObjectOrEmptyParams(params); err != nil {
			return nil, err
		}
		return s.Status(ctx)
	})

	srv.Register("auth.refresh", func(ctx context.Context, params json.RawMessage) (any, error) {
		if err := validateObjectOrEmptyParams(params); err != nil {
			return nil, err
		}
		return s.Refresh(ctx)
	})

	srv.Register("auth.logout", func(ctx context.Context, params json.RawMessage) (any, error) {
		if err := validateObjectOrEmptyParams(params); err != nil {
			return nil, err
		}
		return s.Logout(ctx)
	})

	srv.Register("auth.daily_signin", func(ctx context.Context, params json.RawMessage) (any, error) {
		if err := validateObjectOrEmptyParams(params); err != nil {
			return nil, err
		}
		return s.DailySignin(ctx)
	})
}

func (s *Service) DailySignin(ctx context.Context) (DailySigninResult, error) {
	yunbeiPoints, yunbeiAlready := s.performPointmallYunbeiSign(ctx)
	dailyPoints := 0
	dailyAlready := 0

	for _, signType := range []int{0, 1} {
		statusCode, body, err := s.postWeapi(ctx, pathDailyTask, map[string]any{
			"type": signType,
		})
		if err != nil || statusCode < 200 || statusCode >= 300 {
			continue
		}
		var env struct {
			Code  int    `json:"code"`
			Point int    `json:"point"`
			Msg   string `json:"msg"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			continue
		}
		if env.Code == 200 && env.Point > 0 {
			dailyPoints += env.Point
		} else if env.Code == -2 {
			dailyAlready++
		}
	}

	if yunbeiPoints == 0 && !yunbeiAlready {
		yunbeiAlready = s.isYunbeiSignedToday(ctx)
	}

	totalPoints := yunbeiPoints + dailyPoints
	if totalPoints > 0 {
		vipSigned := s.performVipCheckin(ctx)
		msg := "每日云贝签到成功"
		if vipSigned {
			msg = "每日云贝签到与黑胶乐签成功"
		}
		return DailySigninResult{
			Ok:            true,
			AlreadySigned: false,
			Points:        totalPoints,
			VipSigned:     vipSigned,
			Message:       msg,
		}, nil
	}

	if yunbeiAlready || dailyAlready > 0 {
		return DailySigninResult{
			Ok:            true,
			AlreadySigned: true,
			Points:        0,
			VipSigned:     false,
			Message:       "今日已签到",
		}, nil
	}

	return DailySigninResult{
		Ok:            false,
		AlreadySigned: false,
		Points:        0,
		VipSigned:     false,
		Message:       "云贝签到未成功，请稍后重试",
	}, nil
}

func (s *Service) performPointmallYunbeiSign(ctx context.Context) (int, bool) {
	code, body, err := s.postWeapi(ctx, pathYunbeiPointmallSign, map[string]any{})
	if err != nil || code < 200 || code >= 300 {
		return 0, false
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
		Data    struct {
			Sign      bool `json:"sign"`
			YunbeiNum int  `json:"yunbeiNum"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &env) != nil {
		return 0, false
	}
	if env.Code == 200 {
		if env.Data.Sign {
			pts := env.Data.YunbeiNum
			if pts <= 0 {
				pts = 1
			}
			return pts, false
		}
		return 0, true
	}
	if env.Code == -2 || strings.Contains(env.Message+env.Msg, "已签到") {
		return 0, true
	}
	return 0, false
}

func (s *Service) isYunbeiSignedToday(ctx context.Context) bool {
	if code, body, err := s.postWeapi(ctx, pathYunbeiTodayGet, map[string]any{}); err == nil &&
		code >= 200 && code < 300 {
		var env struct {
			Code int `json:"code"`
			Data any `json:"data"`
		}
		if json.Unmarshal(body, &env) == nil && env.Code == 200 {
			if b, ok := env.Data.(bool); ok && b {
				return true
			}
			if m, ok := env.Data.(map[string]any); ok {
				for _, key := range []string{"todaySignedIn", "signed", "mobileSign", "pcSign"} {
					if b, ok := m[key].(bool); ok && b {
						return true
					}
				}
			}
		}
	}
	if code, body, err := s.postWeapi(ctx, pathYunbeiUserInfo, map[string]any{}); err == nil &&
		code >= 200 && code < 300 {
		var env struct {
			Code       int  `json:"code"`
			MobileSign bool `json:"mobileSign"`
			PCSign     bool `json:"pcSign"`
		}
		if json.Unmarshal(body, &env) == nil && env.Code == 200 && (env.MobileSign || env.PCSign) {
			return true
		}
	}
	return false
}

func (s *Service) performVipCheckin(ctx context.Context) bool {
	statusCode, body, err := s.postWeapi(ctx, pathVipSign, map[string]any{})
	signed := false
	if err == nil && statusCode >= 200 && statusCode < 300 {
		var env struct {
			Code int `json:"code"`
			Data struct {
				Success     bool `json:"success"`
				AlreadySign bool `json:"alreadySign"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &env) == nil && env.Code == 200 && env.Data.Success && !env.Data.AlreadySign {
			signed = true
		}
	}
	_, _, _ = s.postWeapi(ctx, pathVipCheckinDetail, map[string]any{
		"signDayTime": strconv.FormatInt(time.Now().UnixMilli(), 10),
		"type":        "1",
	})
	_, _, _ = s.postWeapi(ctx, pathVipTaskReward, map[string]any{})
	return signed
}

func (s *Service) applyDesktopAntiRiskCookies() {
	util.ApplyRequestStrategy(s.jar)
	s.jar.SetCookies(canonicalNeteaseOrigin, []*http.Cookie{
		{Name: "os", Value: "pc"},
		{Name: "appver", Value: "3.0.18.203152"},
		{Name: "NMTID", Value: util.RandStringRunes(32)},
	})
}

func (s *Service) QrCreate(ctx context.Context) (contract.QrLoginTicket, error) {
	s.applyDesktopAntiRiskCookies()
	statusCode, body, err := s.postWeapi(ctx, pathQrUnikey, map[string]any{
		"type":         1,
		"noCheckToken": true,
	})
	if err != nil {
		return contract.QrLoginTicket{}, err
	}
	if inspectErr := gateway.InspectUpstreamResponse(statusCode, body); inspectErr != nil {
		if rpcErr, ok := inspectErr.(*rpc.RpcError); ok && rpcErr.Code == contract.ErrCodeRateLimited {
			s.applyDesktopAntiRiskCookies()
			statusCode, body, err = s.postWeapi(ctx, pathQrUnikey, map[string]any{
				"type":         3,
				"noCheckToken": true,
			})
			if err != nil {
				return contract.QrLoginTicket{}, err
			}
			if retryErr := gateway.InspectUpstreamResponse(statusCode, body); retryErr != nil {
				return contract.QrLoginTicket{}, retryErr
			}
		} else {
			return contract.QrLoginTicket{}, inspectErr
		}
	}
	unikey := strings.TrimSpace(gateway.ParseStringField(body, "unikey"))
	if unikey == "" {
		unikey = strings.TrimSpace(gateway.ParseStringField(body, "data", "unikey"))
	}
	if unikey == "" {
		return contract.QrLoginTicket{}, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response missing unikey",
		)
	}
	chainID := util.GenerateChainID(s.jar)
	qrURL := defaultQRLoginBaseURL + "/login?codekey=" +
		url.QueryEscape(unikey) + "&chainId=" + url.QueryEscape(chainID)
	return contract.QrLoginTicket{
		UniKey: unikey,
		QrURL:  qrURL,
	}, nil
}

func (s *Service) QrPoll(ctx context.Context, unikey string) (contract.QrPollState, error) {
	cleanedKey := strings.TrimSpace(unikey)
	if cleanedKey == "" {
		return contract.QrPollState{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"unikey must not be empty",
		)
	}
	util.ApplyRequestStrategy(s.jar)
	statusCode, body, err := s.postWeapi(ctx, pathQrClientPoll, map[string]any{
		"key":          cleanedKey,
		"type":         1,
		"noCheckToken": true,
	})
	if err != nil {
		return contract.QrPollState{}, err
	}
	code, err := gateway.InspectAndExtractCode(statusCode, body, 800, 801, 802, 803)
	if err != nil {
		return contract.QrPollState{}, err
	}
	switch code {
	case 800:
		return contract.QrPollState{Status: "expired"}, nil
	case 801:
		return contract.QrPollState{Status: "waiting_scan"}, nil
	case 802:
		nick := strings.TrimSpace(gateway.ParseStringField(body, "nickname"))
		if nick == "" {
			nick = strings.TrimSpace(gateway.ParseStringField(body, "data", "nickname"))
		}
		state := contract.QrPollState{Status: "waiting_confirm"}
		if nick != "" {
			state.Nickname = &nick
		}
		return state, nil
	case 803, 200:
		s.mergeBodyCookies(body)
		return contract.NewAuthorizedQrPollState(s.jar.ExportCookieSnapshot()), nil
	default:
		return contract.QrPollState{}, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"unexpected qr poll business code: %d",
			code,
		)
	}
}

type accountGetPayload struct {
	Account *struct {
		ID            int64  `json:"id"`
		VipType       *int32 `json:"vipType"`
		AnonimousUser bool   `json:"anonimousUser"`
	} `json:"account"`
	Profile *struct {
		UserID    int64  `json:"userId"`
		Nickname  string `json:"nickname"`
		AvatarURL string `json:"avatarUrl"`
		VipType   *int32 `json:"vipType"`
	} `json:"profile"`
}

func (s *Service) Status(ctx context.Context) (contract.AuthSessionStatus, error) {
	statusCode, body, err := s.postWeapi(ctx, pathAccountGet, nil)
	if err != nil {
		return contract.AuthSessionStatus{}, err
	}
	if err := gateway.InspectUpstreamResponse(statusCode, body); err != nil {
		return contract.AuthSessionStatus{}, err
	}
	var parsed accountGetPayload
	if err := gateway.DecodeJSON(body, &parsed); err != nil {
		return contract.AuthSessionStatus{}, err
	}
	if parsed.Profile == nil || parsed.Profile.UserID <= 0 {
		return contract.AuthSessionStatus{LoggedIn: false}, nil
	}
	if parsed.Account != nil && parsed.Account.AnonimousUser {
		return contract.AuthSessionStatus{LoggedIn: false}, nil
	}

	uid := parsed.Profile.UserID
	out := contract.AuthSessionStatus{
		LoggedIn: true,
		UserID:   &uid,
	}
	if nick := strings.TrimSpace(parsed.Profile.Nickname); nick != "" {
		out.Nickname = &nick
	}
	if avatar := strings.TrimSpace(parsed.Profile.AvatarURL); avatar != "" {
		out.AvatarURL = &avatar
	}
	out.VipType = resolveVipType(parsed.Profile.VipType, parsed.Account)
	staticURL, dynamicURL, label := s.fetchOfficialVipBadge(ctx, uid)
	if staticURL != "" || dynamicURL != "" || label != "" {
		if staticURL != "" {
			out.VipIconURL = &staticURL
		} else if dynamicURL != "" {
			out.VipIconURL = &dynamicURL
		}
		if dynamicURL != "" {
			out.VipDynamicIconURL = &dynamicURL
		}
		if label != "" {
			out.VipLabel = &label
		}
	}
	return out, nil
}

func normalizeHTTPS(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "http://") {
		return "https://" + strings.TrimPrefix(trimmed, "http://")
	}
	return trimmed
}

func (s *Service) fetchOfficialVipBadge(ctx context.Context, uid int64) (string, string, string) {
	s.vipMu.Lock()
	if s.vipCache != nil && s.vipCache.userID == uid && time.Since(s.vipCache.fetchedAt) < 30*time.Minute {
		c := *s.vipCache
		s.vipMu.Unlock()
		return c.staticURL, c.dynamicURL, c.label
	}
	fallback := s.vipCache
	s.vipMu.Unlock()

	statusCode, body, err := s.postWeapi(ctx, pathVipInfoFront, map[string]any{})
	if err != nil || statusCode < 200 || statusCode >= 300 {
		if fallback != nil && fallback.userID == uid {
			return fallback.staticURL, fallback.dynamicURL, fallback.label
		}
		return "", "", ""
	}
	type vipTierInfo struct {
		VipCode        int    `json:"vipCode"`
		ExpireTime     int64  `json:"expireTime"`
		IconURL        string `json:"iconUrl"`
		DynamicIconURL string `json:"dynamicIconUrl"`
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			RedVipLevel  int         `json:"redVipLevel"`
			Redplus      vipTierInfo `json:"redplus"`
			Associator   vipTierInfo `json:"associator"`
			MusicPackage vipTierInfo `json:"musicPackage"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &env) != nil || env.Code != 200 {
		if fallback != nil && fallback.userID == uid {
			return fallback.staticURL, fallback.dynamicURL, fallback.label
		}
		return "", "", ""
	}
	nowMs := time.Now().UnixMilli()
	pick := func(t vipTierInfo, fallbackLabel string) (string, string, string) {
		if t.ExpireTime <= nowMs && t.VipCode <= 0 {
			return "", "", ""
		}
		staticURL := normalizeHTTPS(t.IconURL)
		dynamicURL := normalizeHTTPS(t.DynamicIconURL)
		if staticURL != "" || dynamicURL != "" {
			return staticURL, dynamicURL, fallbackLabel
		}
		return "", "", ""
	}
	sURL, dURL, label := pick(env.Data.Redplus, "黑胶 SVIP")
	if sURL == "" && dURL == "" {
		sURL, dURL, label = pick(env.Data.Associator, "黑胶 VIP")
	}
	if sURL == "" && dURL == "" {
		sURL, dURL, label = pick(env.Data.MusicPackage, "音乐包")
	}
	if sURL != "" || dURL != "" {
		s.vipMu.Lock()
		s.vipCache = &cachedVipBadge{
			userID:     uid,
			staticURL:  sURL,
			dynamicURL: dURL,
			label:      label,
			fetchedAt:  time.Now(),
		}
		s.vipMu.Unlock()
	}
	return sURL, dURL, label
}

func resolveVipType(
	profileVip *int32,
	account *struct {
		ID            int64  `json:"id"`
		VipType       *int32 `json:"vipType"`
		AnonimousUser bool   `json:"anonimousUser"`
	},
) *int32 {
	if profileVip != nil && *profileVip > 0 {
		v := *profileVip
		return &v
	}
	if account != nil && account.VipType != nil && *account.VipType > 0 {
		v := *account.VipType
		return &v
	}
	if profileVip != nil {
		v := *profileVip
		return &v
	}
	if account != nil && account.VipType != nil {
		v := *account.VipType
		return &v
	}
	return nil
}

func (s *Service) Refresh(ctx context.Context) (RefreshResult, error) {
	statusCode, body, err := s.postWeapi(ctx, pathTokenRefresh, nil)
	if err != nil {
		return RefreshResult{}, err
	}
	if err := gateway.InspectUpstreamResponse(statusCode, body); err != nil {
		return RefreshResult{}, err
	}
	s.mergeBodyCookies(body)
	return RefreshResult{CookieSnapshot: s.jar.ExportCookieSnapshot()}, nil
}

func (s *Service) Logout(ctx context.Context) (LogoutResult, error) {
	if s.hasActiveSessionCookies() {
		_, _, _ = s.postWeapi(ctx, pathLogout, nil)
	}
	s.jar.Clear()
	s.vipMu.Lock()
	s.vipCache = nil
	s.vipMu.Unlock()
	return LogoutResult{Ok: true}, nil
}

func (s *Service) hasActiveSessionCookies() bool {
	for _, c := range s.jar.Cookies(canonicalNeteaseOrigin) {
		if c == nil || c.Name == "sDeviceId" {
			continue
		}
		if strings.TrimSpace(c.Value) != "" {
			return true
		}
	}
	return false
}

func (s *Service) postWeapi(
	ctx context.Context,
	endpointPath string,
	rawParams map[string]any,
) (float64, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	payload := make(map[string]any, len(rawParams)+1)
	for k, v := range rawParams {
		payload[k] = v
	}
	if _, hasCsrf := payload["csrf_token"]; !hasCsrf {
		payload["csrf_token"] = util.GetCsrfToken(s.jar)
	}
	encrypted, encErr := util.ApiParamsEncode(payload)
	if encErr != nil {
		return 0, nil, rpc.NewErrorf(contract.ErrCodeInternalError, "encode weapi params: %v", encErr)
	}
	form := url.Values{}
	form.Set("params", encrypted["params"])
	form.Set("encSecKey", encrypted["encSecKey"])

	targetURL := s.baseURL + endpointPath
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		targetURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return 0, nil, rpc.NewErrorf(contract.ErrCodeInternalError, "build upstream request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", desktopUserAgent)
	req.Header.Set("Referer", defaultUpstreamBaseURL)

	customHost := !isNeteaseHostname(req.URL.Hostname())
	if customHost {
		s.attachNeteaseCookiesToRequest(req)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream request failed: %v",
			err,
		)
	}
	defer resp.Body.Close()

	if customHost {
		s.syncResponseCookiesToNeteaseOrigin(resp.Cookies())
	}

	limited := io.LimitReader(resp.Body, maxUpstreamBodyBytes+1)
	bodyBytes, readErr := io.ReadAll(limited)
	if readErr != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"read upstream response failed: %v",
			readErr,
		)
	}
	if len(bodyBytes) > maxUpstreamBodyBytes {
		return 0, nil, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response exceeds size limit",
		)
	}
	return float64(resp.StatusCode), bodyBytes, nil
}

func (s *Service) attachNeteaseCookiesToRequest(req *http.Request) {
	present := make(map[string]bool)
	for _, existing := range s.jar.Cookies(req.URL) {
		if existing != nil && existing.Name != "" {
			present[existing.Name] = true
		}
	}
	for _, c := range s.jar.Cookies(canonicalNeteaseOrigin) {
		if c == nil || c.Name == "" || present[c.Name] {
			continue
		}
		req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		present[c.Name] = true
	}
}

func (s *Service) syncResponseCookiesToNeteaseOrigin(cookies []*http.Cookie) {
	if len(cookies) == 0 {
		return
	}
	normalized := make([]*http.Cookie, 0, len(cookies))
	for _, c := range cookies {
		if c == nil || strings.TrimSpace(c.Name) == "" {
			continue
		}
		cp := *c
		if cp.Domain != "" && !isNeteaseHostname(strings.TrimPrefix(cp.Domain, ".")) {
			cp.Domain = ""
		}
		normalized = append(normalized, &cp)
	}
	if len(normalized) > 0 {
		s.jar.SetCookies(canonicalNeteaseOrigin, normalized)
	}
}

func (s *Service) mergeBodyCookies(body []byte) {
	rawCookie := strings.TrimSpace(gateway.ParseStringField(body, "cookie"))
	if rawCookie == "" {
		rawCookie = strings.TrimSpace(gateway.ParseStringField(body, "data", "cookie"))
	}
	if rawCookie == "" {
		return
	}
	parsed := parseUpstreamCookieHeaderBlob(rawCookie)
	if len(parsed) > 0 {
		s.jar.SetCookies(canonicalNeteaseOrigin, parsed)
	}
}

func parseUpstreamCookieHeaderBlob(raw string) []*http.Cookie {
	normalized := strings.ReplaceAll(raw, "\r\n", ";")
	normalized = strings.ReplaceAll(normalized, "\n", ";")
	segments := strings.Split(normalized, ";")
	out := make([]*http.Cookie, 0, len(segments))
	for _, seg := range segments {
		part := strings.TrimSpace(seg)
		if part == "" {
			continue
		}
		name, val, hasEq := strings.Cut(part, "=")
		if !hasEq {
			continue
		}
		cleanName := strings.TrimSpace(name)
		cleanVal := strings.TrimSpace(val)
		if cleanName == "" || cleanVal == "" || isCookieAttrName(cleanName) {
			continue
		}
		out = append(out, &http.Cookie{
			Name:  cleanName,
			Value: cleanVal,
			Path:  "/",
		})
	}
	return out
}

func isCookieAttrName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "path", "domain", "expires", "max-age", "samesite", "priority", "httponly", "secure", "partitioned":
		return true
	default:
		return false
	}
}

func isNeteaseHostname(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "music.163.com" || strings.HasSuffix(h, ".music.163.com")
}

func validateObjectOrEmptyParams(params json.RawMessage) error {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] != '{' || !json.Valid(trimmed) {
		return rpc.NewError(contract.ErrCodeInvalidParams, "params must be a json object")
	}
	return nil
}

func decodeQrPollParams(params json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{' {
		return "", rpc.NewError(contract.ErrCodeInvalidParams, "qr_poll requires json object params")
	}
	var parsed QrPollParams
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return "", rpc.NewErrorf(contract.ErrCodeInvalidParams, "invalid qr_poll params: %v", err)
	}
	cleaned := strings.TrimSpace(parsed.UniKey)
	if cleaned == "" {
		return "", rpc.NewError(contract.ErrCodeInvalidParams, "unikey must not be empty")
	}
	return cleaned, nil
}

func mustParseOrigin(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return u
}
