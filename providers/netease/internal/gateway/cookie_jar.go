package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/rpc"
	"github.com/go-musicfox/netease-music/util"
)

const (
	neteaseCookieDomain = ".music.163.com"
	cookieTTL           = 365 * 24 * time.Hour
	sDeviceIDCookieName = "sDeviceId"
)

var (
	_ http.CookieJar = (*SessionCookieJar)(nil)

	globalJarOnce sync.Once
	globalJarInst *SessionCookieJar

	defaultNeteaseOrigins = []string{
		"https://music.163.com",
		"https://interface.music.163.com",
		"https://interface3.music.163.com",
	}
)

type SessionCookieJar struct {
	mu      sync.RWMutex
	inner   *cookiejar.Jar
	origins []*url.URL
	seen    map[string]bool
}

type ImportCookiesParams struct {
	CookieSnapshot *string `json:"cookie_snapshot"`
	Cookies        *string `json:"cookies"`
}

type ImportCookiesResult struct {
	Ok bool `json:"ok"`
}

type ExportCookiesResult struct {
	CookieSnapshot string `json:"cookie_snapshot"`
}

type jsonCookieEntry struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func NewSessionCookieJar() *SessionCookieJar {
	jar := &SessionCookieJar{}
	jar.mu.Lock()
	jar.resetStoreLocked()
	jar.ensureSDeviceIDLocked("")
	jar.mu.Unlock()
	return jar
}

func NewSessionCookieJarWithDeviceID(deviceID string) *SessionCookieJar {
	jar := &SessionCookieJar{}
	jar.mu.Lock()
	jar.resetStoreLocked()
	jar.ensureSDeviceIDLocked(deviceID)
	jar.mu.Unlock()
	return jar
}

func InitGlobalJar() *SessionCookieJar {
	globalJarOnce.Do(func() {
		if util.HTTPClientTimeout <= 0 {
			util.HTTPClientTimeout = 15 * time.Second
		}
		persistedID := ResolvePersistentDeviceID("")
		jar := NewSessionCookieJarWithDeviceID(persistedID)
		util.SetGlobalCookieJar(jar)
		if strings.TrimSpace(util.CheckSDeviceId(jar)) == "" {
			jar.mu.Lock()
			jar.ensureSDeviceIDLocked(persistedID)
			jar.mu.Unlock()
		}
		_ = util.GetGlobalCookieJar()
		globalJarInst = jar
	})
	return globalJarInst
}

func (j *SessionCookieJar) resetStoreLocked() {
	inner, _ := cookiejar.New(nil)
	j.inner = inner
	j.origins = make([]*url.URL, 0, len(defaultNeteaseOrigins)+2)
	j.seen = make(map[string]bool, len(defaultNeteaseOrigins)+2)
	for _, raw := range defaultNeteaseOrigins {
		if u, err := url.Parse(raw); err == nil {
			j.trackOriginLocked(u)
		}
	}
}

func (j *SessionCookieJar) trackOriginLocked(u *url.URL) {
	if u == nil || u.Scheme == "" || u.Host == "" {
		return
	}
	originKey := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	if j.seen[originKey] {
		return
	}
	parsed, err := url.Parse(originKey)
	if err != nil {
		return
	}
	j.seen[originKey] = true
	j.origins = append(j.origins, parsed)
}

func isNeteaseHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "music.163.com" || strings.HasSuffix(h, ".music.163.com")
}

func (j *SessionCookieJar) ensureSDeviceIDLocked(preferred string) {
	current := j.readCookieValueLocked(sDeviceIDCookieName)
	if current != "" {
		return
	}
	devID := strings.TrimSpace(preferred)
	if devID == "" {
		devID = util.GenerateSDeviceId()
	}
	j.writeNeteasePairsLocked(map[string]string{sDeviceIDCookieName: devID})
}

func (j *SessionCookieJar) readCookieValueLocked(name string) string {
	for _, origin := range j.origins {
		for _, c := range j.inner.Cookies(origin) {
			if c.Name == name && strings.TrimSpace(c.Value) != "" {
				return c.Value
			}
		}
	}
	return ""
}

func (j *SessionCookieJar) writeNeteasePairsLocked(pairs map[string]string) {
	if len(pairs) == 0 {
		return
	}
	expiresAt := time.Now().UTC().Add(cookieTTL)
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	batch := make([]*http.Cookie, 0, len(keys))
	for _, k := range keys {
		v := pairs[k]
		if k == "" || v == "" {
			continue
		}
		batch = append(batch, &http.Cookie{
			Name:    k,
			Value:   v,
			Path:    "/",
			Domain:  neteaseCookieDomain,
			Expires: expiresAt,
		})
	}
	if len(batch) == 0 {
		return
	}
	for _, rawOrigin := range defaultNeteaseOrigins {
		if target, err := url.Parse(rawOrigin); err == nil {
			j.trackOriginLocked(target)
			j.inner.SetCookies(target, batch)
		}
	}
}

func (j *SessionCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if u == nil || len(cookies) == 0 {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()

	j.trackOriginLocked(u)
	netease := isNeteaseHost(u.Hostname())
	expiresFallback := time.Now().UTC().Add(cookieTTL)

	normalized := make([]*http.Cookie, 0, len(cookies))
	for _, c := range cookies {
		if c == nil || strings.TrimSpace(c.Name) == "" {
			continue
		}
		cp := *c
		if cp.Path == "" {
			cp.Path = "/"
		}
		if netease {
			if cp.Domain == "" || isNeteaseHost(strings.TrimPrefix(cp.Domain, ".")) {
				cp.Domain = neteaseCookieDomain
			}
			if cp.MaxAge == 0 && cp.Expires.IsZero() && cp.Value != "" {
				cp.Expires = expiresFallback
			}
		}
		normalized = append(normalized, &cp)
	}
	if len(normalized) == 0 {
		return
	}
	j.inner.SetCookies(u, normalized)
	if netease {
		for _, rawOrigin := range defaultNeteaseOrigins {
			if target, err := url.Parse(rawOrigin); err == nil {
				j.inner.SetCookies(target, normalized)
			}
		}
	}
}

func (j *SessionCookieJar) Cookies(u *url.URL) []*http.Cookie {
	if u == nil {
		return nil
	}
	j.mu.RLock()
	defer j.mu.RUnlock()
	src := j.inner.Cookies(u)
	if len(src) == 0 {
		return nil
	}
	out := make([]*http.Cookie, len(src))
	for i, c := range src {
		cp := *c
		out[i] = &cp
	}
	return out
}

func (j *SessionCookieJar) ImportCookieSnapshot(raw string) error {
	pairs, err := parseCookieSnapshotInput(raw)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	preservedDeviceID := j.readCookieValueLocked(sDeviceIDCookieName)
	j.resetStoreLocked()
	j.writeNeteasePairsLocked(pairs)
	j.ensureSDeviceIDLocked(preservedDeviceID)
	return nil
}

func (j *SessionCookieJar) ExportCookieSnapshot() string {
	j.mu.RLock()
	defer j.mu.RUnlock()

	merged := make(map[string]string)
	for _, origin := range j.origins {
		for _, c := range j.inner.Cookies(origin) {
			name := strings.TrimSpace(c.Name)
			val := strings.TrimSpace(c.Value)
			if name != "" && val != "" {
				merged[name] = val
			}
		}
	}
	if len(merged) == 0 {
		return ""
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+merged[k])
	}
	return strings.Join(parts, "; ")
}

func (j *SessionCookieJar) Clear() {
	j.mu.Lock()
	defer j.mu.Unlock()
	preservedDeviceID := j.readCookieValueLocked(sDeviceIDCookieName)
	j.resetStoreLocked()
	j.ensureSDeviceIDLocked(preservedDeviceID)
}

func parseCookieSnapshotInput(raw string) (map[string]string, error) {
	trimmed := strings.TrimSpace(raw)
	out := make(map[string]string)
	if trimmed == "" {
		return out, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var entries []jsonCookieEntry
		if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
			return nil, fmt.Errorf("invalid json cookie array: %w", err)
		}
		for _, item := range entries {
			k := strings.TrimSpace(item.Name)
			v := strings.TrimSpace(item.Value)
			if k != "" && v != "" && !isIgnoredCookieAttribute(k) {
				out[k] = v
			}
		}
		return out, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var kv map[string]string
		if err := json.Unmarshal([]byte(trimmed), &kv); err != nil {
			return nil, fmt.Errorf("invalid json cookie map: %w", err)
		}
		for k, v := range kv {
			ck := strings.TrimSpace(k)
			cv := strings.TrimSpace(v)
			if ck != "" && cv != "" && !isIgnoredCookieAttribute(ck) {
				out[ck] = cv
			}
		}
		return out, nil
	}

	normalized := strings.ReplaceAll(trimmed, "\r\n", ";")
	normalized = strings.ReplaceAll(normalized, "\n", ";")
	for _, segment := range strings.Split(normalized, ";") {
		part := strings.TrimSpace(segment)
		if part == "" {
			continue
		}
		name, val, hasEq := strings.Cut(part, "=")
		if !hasEq {
			if isBareCookieFlag(part) {
				continue
			}
			return nil, fmt.Errorf("malformed cookie segment %q", part)
		}
		cleanName := strings.TrimSpace(name)
		cleanVal := strings.TrimSpace(val)
		if cleanName == "" {
			return nil, fmt.Errorf("empty cookie name in segment %q", part)
		}
		if isIgnoredCookieAttribute(cleanName) || cleanVal == "" {
			continue
		}
		out[cleanName] = cleanVal
	}
	return out, nil
}

func isIgnoredCookieAttribute(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "path", "domain", "expires", "max-age", "samesite", "priority":
		return true
	default:
		return false
	}
}

func isBareCookieFlag(token string) bool {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "httponly", "secure", "partitioned":
		return true
	default:
		return false
	}
}

func extractSnapshotParam(params json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", errors.New("missing cookie_snapshot parameter")
	}
	if trimmed[0] == '"' {
		var direct string
		if err := json.Unmarshal(trimmed, &direct); err != nil {
			return "", err
		}
		return direct, nil
	}
	if trimmed[0] == '{' {
		var obj ImportCookiesParams
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return "", err
		}
		if obj.CookieSnapshot != nil {
			return *obj.CookieSnapshot, nil
		}
		if obj.Cookies != nil {
			return *obj.Cookies, nil
		}
		return "", errors.New("missing cookie_snapshot field")
	}
	return "", errors.New("invalid params format for auth.import_cookies")
}

func RegisterCookieHandlers(srv *rpc.Server, jar *SessionCookieJar) {
	if srv == nil {
		return
	}
	targetJar := jar
	if targetJar == nil {
		targetJar = InitGlobalJar()
	}

	srv.Register("auth.import_cookies", func(ctx context.Context, params json.RawMessage) (any, error) {
		rawSnap, err := extractSnapshotParam(params)
		if err != nil {
			return nil, rpc.NewError(contract.ErrCodeInvalidParams, err.Error())
		}
		if err := targetJar.ImportCookieSnapshot(rawSnap); err != nil {
			return nil, rpc.NewError(contract.ErrCodeInvalidParams, err.Error())
		}
		return ImportCookiesResult{Ok: true}, nil
	})

	srv.Register("auth.export_cookies", func(ctx context.Context, params json.RawMessage) (any, error) {
		return ExportCookiesResult{CookieSnapshot: targetJar.ExportCookieSnapshot()}, nil
	})
}
