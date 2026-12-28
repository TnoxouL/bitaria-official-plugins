package catalog

import (
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
	"github.com/go-musicfox/netease-music/util"
)

const (
	defaultMainOrigin      = "https://music.163.com"
	defaultInterfaceOrigin = "https://interface3.music.163.com"
	defaultClientLogOrigin = "https://clientlogusf.music.163.com"
	maxCatalogBodyBytes    = 8 * 1024 * 1024
	catalogUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

	pathSearch                  = "/weapi/cloudsearch/get/web"
	pathAccountInfo             = "/weapi/nuser/account/get"
	pathUserPlaylists           = "/weapi/user/playlist"
	pathPlaylistDetail          = "/api/v6/playlist/detail"
	pathPlaylistDetailWe        = "/weapi/v6/playlist/detail"
	pathSongDetail              = "/weapi/v3/song/detail"
	pathDailyRecommend          = "/weapi/v3/discovery/recommend/songs"
	pathPersonalFM              = "/weapi/v1/radio/get"
	pathScrobble                = "/weapi/feedback/weblog"
	pathUserCloud               = "/weapi/v1/cloud/get"
	pathDjProgram               = "/weapi/dj/program/byradio"
	pathLyricV1                 = "/eapi/song/lyric/v1"
	pathLyricV1EapiKey          = "/api/song/lyric/v1"
	pathLyricLegacy             = "/api/song/lyric"
	pathLyricLegacyWe           = "/weapi/song/lyric"
	pathCloudLyric              = "/eapi/cloud/lyric/get"
	pathCloudLyricKey           = "/api/cloud/lyric/get"
	pathTrackLike               = "/weapi/radio/like"
	pathLikedIDs                = "/weapi/song/like/get"
	pathPlaylistSub             = "/weapi/playlist/subscribe"
	pathPlaylistUnsub           = "/weapi/playlist/unsubscribe"
	pathIntelligenceList        = "/weapi/playmode/intelligence/list"
	pathRecommendRes            = "/weapi/v1/discovery/recommend/resource"
	pathToplist                 = "/weapi/toplist"
	pathArtistDetailBase        = "/weapi/v1/artist/"
	pathArtistAlbumsBase        = "/weapi/artist/albums/"
	pathAlbumDetailBase         = "/weapi/v1/album/"
	pathRecentSongs             = "/weapi/play-record/song/list"
	pathSubbedPodcasts          = "/weapi/djradio/get/subed"
	pathPersonalRoaming         = "/eapi/aidj/content/rcmd/info"
	pathPersonalRoamKey         = "/api/aidj/content/rcmd/info"
	pathCommentList             = "/eapi/v2/resource/comments"
	pathCommentListKey          = "/api/v2/resource/comments"
	pathCommentFloor            = "/weapi/resource/comment/floor/get"
	pathMusicDetail             = "/eapi/song/music/detail/get"
	pathMusicDetailKey          = "/api/song/music/detail/get"
	pathPlaylistCreate          = "/weapi/playlist/create"
	pathWeapiBatch              = "/weapi/batch"
	pathBatchPlaylistUpdateName = "/api/playlist/update/name"
	pathBatchPlaylistUpdateDesc = "/api/playlist/desc/update"
	pathPlaylistRemove          = "/weapi/playlist/remove"
	pathPlaylistManipulate      = "/weapi/playlist/manipulate/tracks"
	pathRadioModeEapi           = "/eapi/v1/radio/get"
	pathRadioModeKey            = "/api/v1/radio/get"
	pathFmTrash                 = "/weapi/radio/trash/add"
	pathLtStatus                = "/weapi/listen/together/status/get"
	pathLtRoomCreate            = "/eapi/listen/together/room/create"
	pathLtRoomCreateKey         = "/api/listen/together/room/create"
	pathLtRoomCheck             = "/eapi/listen/together/room/check"
	pathLtRoomCheckKey          = "/api/listen/together/room/check"
	pathLtAccept                = "/eapi/listen/together/play/invitation/accept"
	pathLtAcceptKey             = "/api/listen/together/play/invitation/accept"
	pathLtHeartbeat             = "/eapi/listen/together/heartbeat"
	pathLtHeartbeatKey          = "/api/listen/together/heartbeat"
	pathLtPlayCommand           = "/eapi/listen/together/play/command/report"
	pathLtPlayCommandKey        = "/api/listen/together/play/command/report"
	pathLtSyncListCmd           = "/eapi/listen/together/sync/list/command/report"
	pathLtSyncListCmdKey        = "/api/listen/together/sync/list/command/report"
	pathLtSyncPlaylist          = "/eapi/listen/together/sync/playlist/get"
	pathLtSyncPlaylistKey       = "/api/listen/together/sync/playlist/get"
	pathLtEnd                   = "/eapi/listen/together/end/v2"
	pathLtEndKey                = "/api/listen/together/end/v2"
)

var canonicalMainOriginURL = mustParseCatalogURL(defaultMainOrigin)

func mustParseCatalogURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return u
}

type upstreamCaller interface {
	search(ctx context.Context, keywords, categoryType string, limit, offset uint32) ([]byte, error)
	accountInfo(ctx context.Context) ([]byte, error)
	userPlaylists(ctx context.Context, uid string, limit, offset uint32) ([]byte, error)
	playlistDetail(ctx context.Context, id string) ([]byte, error)
	songDetail(ctx context.Context, ids []string) ([]byte, error)
	recommendSongs(ctx context.Context) ([]byte, error)
	personalFM(ctx context.Context) ([]byte, error)
	scrobble(ctx context.Context, id, sourceID string, playedSeconds int64) ([]byte, error)
	userCloud(ctx context.Context, limit, offset uint32) ([]byte, error)
	djProgram(ctx context.Context, radioID string, limit, offset uint32) ([]byte, error)
	lyricV1(ctx context.Context, id string) ([]byte, error)
	lyricLegacy(ctx context.Context, id string) ([]byte, error)
	cloudLyric(ctx context.Context, songID, userID string) ([]byte, error)
	likeTrack(ctx context.Context, id string, like bool) ([]byte, error)
	likedSongIDs(ctx context.Context, uid string) ([]byte, error)
	subscribePlaylist(ctx context.Context, id string, subscribe bool) ([]byte, error)
	intelligenceList(
		ctx context.Context,
		songID string,
		playlistID string,
		startSongID string,
		count uint32,
	) ([]byte, error)
	recommendPlaylists(ctx context.Context) ([]byte, error)
	toplists(ctx context.Context) ([]byte, error)
	artistTopSongs(ctx context.Context, id string) ([]byte, error)
	artistAlbums(ctx context.Context, id string, limit, offset uint32) ([]byte, error)
	albumDetail(ctx context.Context, id string) ([]byte, error)
	recentTracks(ctx context.Context, limit uint32) ([]byte, error)
	subscribedPodcasts(ctx context.Context, limit, offset uint32) ([]byte, error)
	personalRoaming(ctx context.Context) ([]byte, error)
	commentList(
		ctx context.Context,
		threadID string,
		sortType string,
		pageNo uint32,
		pageSize uint32,
		cursor string,
	) ([]byte, error)
	commentFloor(
		ctx context.Context,
		parentCommentID string,
		threadID string,
		limit uint32,
		timeMs int64,
	) ([]byte, error)
	commentAdd(ctx context.Context, threadID string, content string) ([]byte, error)
	commentLike(ctx context.Context, threadID string, commentID string, liked bool) ([]byte, error)
	songMusicDetail(ctx context.Context, songID string) ([]byte, error)
	createPlaylist(ctx context.Context, name, privacy string) ([]byte, error)
	updatePlaylist(ctx context.Context, id, name string, description *string) ([]byte, error)
	deletePlaylist(ctx context.Context, id string) ([]byte, error)
	manipulatePlaylistTracks(
		ctx context.Context,
		playlistID string,
		trackIDs []string,
		op string,
	) ([]byte, error)
	personalFmMode(ctx context.Context, mode, subMode string, limit uint32) ([]byte, error)
	fmTrash(ctx context.Context, songID string) ([]byte, error)
	ltStatus(ctx context.Context) ([]byte, error)
	ltRoomCreate(ctx context.Context) ([]byte, error)
	ltRoomCheck(ctx context.Context, roomID string) ([]byte, error)
	ltAccept(ctx context.Context, roomID, inviterID string) ([]byte, error)
	ltHeartbeat(ctx context.Context, roomID, songID, playStatus string, progressMs uint64) ([]byte, error)
	ltPlayCommand(
		ctx context.Context,
		roomID string,
		commandType string,
		progressMs uint64,
		playStatus string,
		formerSongID string,
		targetSongID string,
		clientSeq string,
	) ([]byte, error)
	ltSyncListCommand(
		ctx context.Context,
		roomID string,
		commandType string,
		userID string,
		version string,
		displayList []string,
		randomList []string,
	) ([]byte, error)
	ltSyncPlaylistGet(ctx context.Context, roomID string) ([]byte, error)
	ltEnd(ctx context.Context, roomID string) ([]byte, error)
	postRawEapi(ctx context.Context, eapiPath, signKey string, params map[string]string) ([]byte, error)
	postRawWeapi(ctx context.Context, weapiPath string, params map[string]string) ([]byte, error)
	postRawStealEapi(ctx context.Context, eapiPath, signKey string, params map[string]any) ([]byte, error)
}

func lyricV1FormParams(id string) map[string]string {
	return map[string]string{
		"id":  id,
		"cp":  "false",
		"tv":  "0",
		"lv":  "0",
		"rv":  "0",
		"kv":  "0",
		"yv":  "1",
		"ytv": "1",
		"yrv": "1",
	}
}

func buildSongDetailParams(ids []string) (string, string) {
	type idItem struct {
		ID string `json:"id"`
	}
	items := make([]idItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, idItem{ID: id})
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), "[" + strings.Join(ids, ",") + "]"
}

func buildScrobbleLogsJSON(id, sourceID string, playedSeconds int64) string {
	logs := []map[string]any{
		{
			"action": "play",
			"json": map[string]any{
				"download": 0,
				"end":      "playend",
				"id":       id,
				"sourceId": sourceID,
				"time":     playedSeconds,
				"type":     "song",
				"wifi":     1,
				"source":   "list",
			},
		},
	}
	encoded, _ := json.Marshal(logs)
	return string(encoded)
}

type defaultNeteaseUpstream struct {
	jar    *gateway.SessionCookieJar
	client *http.Client
}

func newDefaultNeteaseUpstream(jar *gateway.SessionCookieJar) *defaultNeteaseUpstream {
	return &defaultNeteaseUpstream{
		jar: jar,
		client: &http.Client{
			Jar:     jar,
			Timeout: 15 * time.Second,
		},
	}
}

func (u *defaultNeteaseUpstream) postEncrypted(
	ctx context.Context,
	targetURL string,
	encrypted map[string]string,
	extraCookies []*http.Cookie,
) ([]byte, error) {
	return u.postEncryptedAllowing(ctx, targetURL, encrypted, extraCookies)
}

func (u *defaultNeteaseUpstream) postEncryptedAllowing(
	ctx context.Context,
	targetURL string,
	encrypted map[string]string,
	extraCookies []*http.Cookie,
	allowedCodes ...int,
) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	values := url.Values{}
	for k, v := range encrypted {
		values.Set(k, v)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		targetURL,
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return nil, rpc.NewErrorf(
			contract.ErrCodeInternalError,
			"failed to build upstream request: %v",
			err,
		)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", catalogUserAgent)
	req.Header.Set("Referer", defaultMainOrigin)
	for _, c := range extraCookies {
		if c != nil && c.Name != "" {
			req.AddCookie(c)
		}
	}

	resp, err := u.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream transport error: %v",
			err,
		)
	}
	defer resp.Body.Close()

	body, readErr := readLimitedBody(ctx, resp.Body)
	if readErr != nil {
		return nil, readErr
	}
	err = gateway.InspectUpstreamResponseAllowing(float64(resp.StatusCode), body, allowedCodes...)
	if err != nil {
		return nil, err
	}
	return body, nil
}

func (u *defaultNeteaseUpstream) postWeapi(
	ctx context.Context,
	origin string,
	endpointPath string,
	rawParams map[string]string,
	extraCookies []*http.Cookie,
) ([]byte, error) {
	return u.postWeapiAllowing(ctx, origin, endpointPath, rawParams, extraCookies)
}

func (u *defaultNeteaseUpstream) postWeapiAllowing(
	ctx context.Context,
	origin string,
	endpointPath string,
	rawParams map[string]string,
	extraCookies []*http.Cookie,
	allowedCodes ...int,
) ([]byte, error) {
	payload := make(map[string]string, len(rawParams)+1)
	for k, v := range rawParams {
		payload[k] = v
	}
	csrfToken := util.GetCsrfToken(u.jar)
	if _, hasCsrf := payload["csrf_token"]; !hasCsrf {
		payload["csrf_token"] = csrfToken
	}
	encrypted := util.Weapi(payload)
	target := origin + endpointPath
	if csrfToken != "" {
		target += "?csrf_token=" + url.QueryEscape(csrfToken)
	}
	return u.postEncryptedAllowing(ctx, target, encrypted, extraCookies, allowedCodes...)
}

func (u *defaultNeteaseUpstream) postEapi(
	ctx context.Context,
	origin string,
	endpointPath string,
	eapiKey string,
	rawParams map[string]string,
) ([]byte, error) {
	jarCookies := u.jar.Cookies(canonicalMainOriginURL)
	csrfToken := util.CookieValueByName(jarCookies, "__csrf", "")
	musicU := util.CookieValueByName(jarCookies, "MUSIC_U", "")
	musicA := util.CookieValueByName(jarCookies, "MUSIC_A", "")
	sDeviceID := util.CookieValueByName(jarCookies, "sDeviceId", "")

	now := time.Now()
	header := map[string]string{
		"osver":       "Microsoft-Windows-10-Professional-build-22631-64bit",
		"deviceId":    sDeviceID,
		"appver":      "3.0.18.203152",
		"versioncode": "3000018",
		"mobilename":  "",
		"buildver":    strconv.FormatInt(now.Unix(), 10),
		"resolution":  "1920x1080",
		"__csrf":      csrfToken,
		"os":          "pc",
		"channel":     "",
		"requestId":   strconv.FormatInt(now.UnixMilli(), 10) + "_" + strconv.Itoa(rand.Intn(1000)),
	}
	if musicU != "" {
		header["MUSIC_U"] = musicU
	}
	if musicA != "" {
		header["MUSIC_A"] = musicA
	}

	eapiData := make(map[string]any, len(rawParams)+1)
	for k, v := range rawParams {
		eapiData[k] = v
	}
	eapiData["header"] = header
	encrypted := util.Eapi(eapiKey, eapiData)

	extraCookies := make([]*http.Cookie, 0, len(header))
	for k, v := range header {
		if v != "" {
			extraCookies = append(extraCookies, &http.Cookie{Name: k, Value: v})
		}
	}
	return u.postEncrypted(ctx, origin+endpointPath, encrypted, extraCookies)
}

func (u *defaultNeteaseUpstream) postRawEapi(
	ctx context.Context,
	eapiPath string,
	signKey string,
	params map[string]string,
) ([]byte, error) {
	return u.postEapi(ctx, defaultMainOrigin, eapiPath, signKey, params)
}

func (u *defaultNeteaseUpstream) postRawWeapi(
	ctx context.Context,
	weapiPath string,
	params map[string]string,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, weapiPath, params, nil)
}

// postRawStealEapi issues a request against the song-steal (star-orbit) eapi
// endpoints. Unlike the desktop weapi/eapi callers these endpoints expect an
// Android client header set and accept non-string (numeric / list) business
// params, so they are encoded with encoding/json the same way the official
// Android client does. Verified live against interface3.music.163.com with a
// real login cookie: /eapi/song/steal/card/square and /eapi/song/steal/user/icon
// return code 200.
func (u *defaultNeteaseUpstream) postRawStealEapi(
	ctx context.Context,
	eapiPath string,
	signKey string,
	params map[string]any,
) ([]byte, error) {
	jarCookies := u.jar.Cookies(canonicalMainOriginURL)
	csrfToken := util.CookieValueByName(jarCookies, "__csrf", "")
	musicU := util.CookieValueByName(jarCookies, "MUSIC_U", "")
	musicA := util.CookieValueByName(jarCookies, "MUSIC_A", "")
	sDeviceID := util.CookieValueByName(jarCookies, "sDeviceId", "")

	now := time.Now()
	header := map[string]string{
		"osver":       "9",
		"deviceId":    sDeviceID,
		"appver":      "9.6.48",
		"versioncode": "90648",
		"mobilename":  "VOG-AL00",
		"buildver":    strconv.FormatInt(now.Unix(), 10),
		"resolution":  "2160x1080",
		"__csrf":      csrfToken,
		"os":          "android",
		"channel":     "netease",
		"brand":       "HUAWEI",
		"requestId":   strconv.FormatInt(now.UnixMilli(), 10) + "_" + strconv.Itoa(rand.Intn(1000)),
	}
	if musicU != "" {
		header["MUSIC_U"] = musicU
	}
	if musicA != "" {
		header["MUSIC_A"] = musicA
	}

	eapiData := make(map[string]any, len(params)+1)
	for k, v := range params {
		eapiData[k] = v
	}
	eapiData["header"] = header
	encrypted := util.Eapi(signKey, eapiData)

	extraCookies := make([]*http.Cookie, 0, len(header))
	for k, v := range header {
		if v != "" {
			extraCookies = append(extraCookies, &http.Cookie{Name: k, Value: v})
		}
	}
	body, err := u.postEncryptedAllowing(ctx, defaultInterfaceOrigin+eapiPath, encrypted, extraCookies, 200, 301, 400)
	if err != nil {
		return nil, err
	}
	return body, nil
}

func (u *defaultNeteaseUpstream) search(
	ctx context.Context,
	keywords string,
	categoryType string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathSearch, map[string]string{
		"s":      keywords,
		"type":   categoryType,
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
	}, nil)
}

func (u *defaultNeteaseUpstream) accountInfo(ctx context.Context) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathAccountInfo, nil, nil)
}

func (u *defaultNeteaseUpstream) userPlaylists(
	ctx context.Context,
	uid string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathUserPlaylists, map[string]string{
		"uid":    uid,
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
	}, nil)
}

func (u *defaultNeteaseUpstream) playlistDetail(ctx context.Context, id string) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathPlaylistDetailWe, map[string]string{
		"id": id,
		"n":  "100000",
		"s":  "8",
	}, nil)
}

func (u *defaultNeteaseUpstream) songDetail(ctx context.Context, ids []string) ([]byte, error) {
	cJSON, idsBracket := buildSongDetailParams(ids)
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathSongDetail,
		map[string]string{"c": cJSON, "ids": idsBracket},
		[]*http.Cookie{{Name: "os", Value: "pc"}},
	)
}

func (u *defaultNeteaseUpstream) recommendSongs(ctx context.Context) ([]byte, error) {
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathDailyRecommend,
		nil,
		[]*http.Cookie{{Name: "os", Value: "ios"}},
	)
}

func (u *defaultNeteaseUpstream) personalFM(ctx context.Context) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathPersonalFM, nil, nil)
}

func (u *defaultNeteaseUpstream) scrobble(
	ctx context.Context,
	id string,
	sourceID string,
	playedSeconds int64,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultClientLogOrigin, pathScrobble, map[string]string{
		"logs": buildScrobbleLogsJSON(id, sourceID, playedSeconds),
	}, nil)
}

func (u *defaultNeteaseUpstream) userCloud(
	ctx context.Context,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathUserCloud,
		map[string]string{
			"limit":  formatUint32(limit),
			"offset": formatUint32(offset),
		},
		[]*http.Cookie{{Name: "os", Value: "pc"}},
	)
}

func (u *defaultNeteaseUpstream) djProgram(
	ctx context.Context,
	radioID string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathDjProgram, map[string]string{
		"radioId": radioID,
		"limit":   formatUint32(limit),
		"offset":  formatUint32(offset),
		"asc":     "",
	}, nil)
}

func (u *defaultNeteaseUpstream) lyricV1(ctx context.Context, id string) ([]byte, error) {
	return u.postEapi(
		ctx,
		defaultInterfaceOrigin,
		pathLyricV1,
		pathLyricV1EapiKey,
		lyricV1FormParams(id),
	)
}

func (u *defaultNeteaseUpstream) lyricLegacy(ctx context.Context, id string) ([]byte, error) {
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathLyricLegacyWe,
		map[string]string{
			"id": id,
			"lv": "-1",
			"kv": "-1",
			"tv": "-1",
		},
		[]*http.Cookie{{Name: "os", Value: "pc"}},
	)
}

func (u *defaultNeteaseUpstream) cloudLyric(
	ctx context.Context,
	songID string,
	userID string,
) ([]byte, error) {
	return u.postEapi(
		ctx,
		defaultMainOrigin,
		pathCloudLyric,
		pathCloudLyricKey,
		map[string]string{
			"userId": userID,
			"songId": songID,
			"lv":     "-1",
			"kv":     "-1",
		},
	)
}

func readLimitedBody(ctx context.Context, r io.Reader) ([]byte, error) {
	limited := io.LimitReader(r, maxCatalogBodyBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"failed to read upstream response: %v",
			err,
		)
	}
	if len(body) > maxCatalogBodyBytes {
		return nil, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response exceeds size limit",
		)
	}
	return body, nil
}

type httpUpstream struct {
	baseURL string
	client  *http.Client
	jar     *gateway.SessionCookieJar
}

func newHTTPUpstream(
	baseURL string,
	customClient *http.Client,
	rt http.RoundTripper,
	jar *gateway.SessionCookieJar,
) *httpUpstream {
	var cli http.Client
	if customClient != nil {
		cli = *customClient
	}
	if rt != nil {
		cli.Transport = rt
	}
	if cli.Jar == nil && jar != nil {
		cli.Jar = jar
	}
	if cli.Timeout <= 0 {
		cli.Timeout = 15 * time.Second
	}
	return &httpUpstream{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:  &cli,
		jar:     jar,
	}
}

func (u *httpUpstream) endpointURL(defaultOrigin, endpointPath string) string {
	if u.baseURL != "" {
		return u.baseURL + endpointPath
	}
	return defaultOrigin + endpointPath
}

func (u *httpUpstream) postForm(
	ctx context.Context,
	defaultOrigin string,
	endpointPath string,
	form map[string]string,
) ([]byte, error) {
	return u.postFormWithCookiesAllowing(ctx, defaultOrigin, endpointPath, form, nil)
}

func (u *httpUpstream) postFormWithCookiesAllowing(
	ctx context.Context,
	defaultOrigin string,
	endpointPath string,
	form map[string]string,
	extraCookies []*http.Cookie,
	allowedCodes ...int,
) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	values := url.Values{}
	for k, v := range form {
		values.Set(k, v)
	}
	target := u.endpointURL(defaultOrigin, endpointPath)
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		target,
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return nil, rpc.NewErrorf(
			contract.ErrCodeInternalError,
			"failed to build upstream request: %v",
			err,
		)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", defaultMainOrigin)
	for _, c := range extraCookies {
		if c != nil && c.Name != "" {
			req.AddCookie(c)
		}
	}

	resp, err := u.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream transport error: %v",
			err,
		)
	}
	defer resp.Body.Close()

	body, readErr := readLimitedBody(ctx, resp.Body)
	if readErr != nil {
		return nil, readErr
	}
	err = gateway.InspectUpstreamResponseAllowing(float64(resp.StatusCode), body, allowedCodes...)
	if err != nil {
		return nil, err
	}
	return body, nil
}

func (u *httpUpstream) search(
	ctx context.Context,
	keywords string,
	categoryType string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathSearch, map[string]string{
		"s":      keywords,
		"type":   categoryType,
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
	})
}

func (u *httpUpstream) accountInfo(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathAccountInfo, nil)
}

func (u *httpUpstream) userPlaylists(
	ctx context.Context,
	uid string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathUserPlaylists, map[string]string{
		"uid":    uid,
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
	})
}

func (u *httpUpstream) playlistDetail(ctx context.Context, id string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathPlaylistDetail, map[string]string{
		"id": id,
		"n":  "100000",
		"s":  "8",
	})
}

func (u *httpUpstream) songDetail(ctx context.Context, ids []string) ([]byte, error) {
	cJSON, idsBracket := buildSongDetailParams(ids)
	return u.postForm(ctx, defaultMainOrigin, pathSongDetail, map[string]string{
		"c":   cJSON,
		"ids": idsBracket,
	})
}

func (u *httpUpstream) recommendSongs(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathDailyRecommend, nil)
}

func (u *httpUpstream) personalFM(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathPersonalFM, nil)
}

func (u *httpUpstream) scrobble(
	ctx context.Context,
	id string,
	sourceID string,
	playedSeconds int64,
) ([]byte, error) {
	return u.postForm(ctx, defaultClientLogOrigin, pathScrobble, map[string]string{
		"logs": buildScrobbleLogsJSON(id, sourceID, playedSeconds),
	})
}

func (u *httpUpstream) userCloud(
	ctx context.Context,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathUserCloud, map[string]string{
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
	})
}

func (u *httpUpstream) djProgram(
	ctx context.Context,
	radioID string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathDjProgram, map[string]string{
		"radioId": radioID,
		"limit":   formatUint32(limit),
		"offset":  formatUint32(offset),
		"asc":     "",
	})
}

func (u *httpUpstream) lyricV1(ctx context.Context, id string) ([]byte, error) {
	return u.postForm(ctx, defaultInterfaceOrigin, pathLyricV1, lyricV1FormParams(id))
}

func (u *httpUpstream) lyricLegacy(ctx context.Context, id string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLyricLegacy, map[string]string{
		"id": id,
		"lv": "-1",
		"kv": "-1",
		"tv": "-1",
	})
}

func (u *httpUpstream) cloudLyric(
	ctx context.Context,
	songID string,
	userID string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathCloudLyric, map[string]string{
		"userId": userID,
		"songId": songID,
		"lv":     "-1",
		"kv":     "-1",
	})
}

func (u *httpUpstream) postRawEapi(
	ctx context.Context,
	eapiPath string,
	_ string,
	params map[string]string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, eapiPath, params)
}

func (u *httpUpstream) postRawWeapi(
	ctx context.Context,
	weapiPath string,
	params map[string]string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, weapiPath, params)
}

func (u *httpUpstream) postRawStealEapi(
	ctx context.Context,
	eapiPath string,
	_ string,
	params map[string]any,
) ([]byte, error) {
	form := make(map[string]string, len(params))
	for k, v := range params {
		switch tv := v.(type) {
		case string:
			form[k] = tv
		default:
			if b, err := json.Marshal(v); err == nil {
				form[k] = string(b)
			}
		}
	}
	return u.postForm(ctx, defaultMainOrigin, eapiPath, form)
}

func formatUint32(v uint32) string {
	return strconv.FormatUint(uint64(v), 10)
}
