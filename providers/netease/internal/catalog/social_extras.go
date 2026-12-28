package catalog

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/rpc"
)

const (
	pathEmojiAllEapi    = "/eapi/social/emoji/bff/home/all"
	keyEmojiAllEapi     = "/api/social/emoji/bff/home/all"
	pathTopicRcmdEapi   = "/eapi/act/topic/rcmd/part"
	keyTopicRcmdEapi    = "/api/act/topic/rcmd/part"
	pathTopicSearchEapi = "/eapi/v1/search/topic/get"
	keyTopicSearchEapi  = "/api/v1/search/topic/get"
	pathSongOnlineEapi  = "/eapi/pl/count/song/onlineUser"
	keySongOnlineEapi   = "/api/pl/count/song/onlineUser"
	pathSongMatchList   = "/eapi/listen/together/song/match/info/list"
	keySongMatchList    = "/api/listen/together/song/match/info/list"
	pathFollowRcmdList  = "/eapi/follow/listen/room/rcmd/list"
	keyFollowRcmdList   = "/api/follow/listen/room/rcmd/list"
	pathSimiUserWeapi   = "/weapi/discovery/simiUser"
	// Star-orbit (song-steal) endpoints reverse-engineered from the official
	// Android RN bundle rn-steal-song. card/square and user/icon are verified
	// live (code 200) and carry the listener cards + avatars shown on the
	// "N people listening" star-orbit page. steal/steal and steal/rcmd require
	// a client device-risk token (X-Ud-Sts) and are intentionally not called.
	pathStealCardSquareEapi = "/eapi/song/steal/card/square"
	keyStealCardSquareEapi  = "/api/song/steal/card/square"
	pathStealUserIconEapi   = "/eapi/song/steal/user/icon"
	keyStealUserIconEapi    = "/api/song/steal/user/icon"
	// mutual/follows/get/v2 is a no-risk-control native eapi that returns the
	// user's mutual-follow listeners with full profile info (avatar, nickname,
	// userId, online/inRoom status, recommendReasons tags). Verified live to
	// return code 200 with real listener data. This is the reliable data source
	// for the star-orbit listener list, since song/steal/card/square returns
	// empty data over the eapi channel (real data requires the risk-controlled
	// xeapi channel).
	pathMutualFollowsEapi = "/eapi/listen/together/mutual/follows/get/v2"
	keyMutualFollowsEapi  = "/api/listen/together/mutual/follows/get/v2"
)

type OfficialEmojiItem struct {
	Code string `json:"code"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Vip  bool   `json:"vip"`
}

type TopicItem struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	ParticipateCount int64  `json:"participate_count"`
	ReadCnt          string `json:"read_cnt"`
}

var (
	emojiCacheMu sync.Mutex
	emojiCache   []OfficialEmojiItem
)

func encryptNeteasePicID(picID int64) string {
	key := []byte("3go8&$8*3*3h0k(2)2")
	idBytes := []byte(fmt.Sprintf("%d", picID))
	for i := range idBytes {
		idBytes[i] ^= key[i%len(key)]
	}
	sum := md5.Sum(idBytes)
	b64 := base64.StdEncoding.EncodeToString(sum[:])
	b64 = strings.ReplaceAll(b64, "/", "_")
	b64 = strings.ReplaceAll(b64, "+", "-")
	return fmt.Sprintf("https://p1.music.126.net/%s/%d.png?param=64y64", b64, picID)
}

func (s *Service) handleEmojis(ctx context.Context, _ json.RawMessage) (any, error) {
	emojiCacheMu.Lock()
	if len(emojiCache) > 0 {
		cached := make([]OfficialEmojiItem, len(emojiCache))
		copy(cached, emojiCache)
		emojiCacheMu.Unlock()
		return map[string]any{"emojis": cached}, nil
	}
	emojiCacheMu.Unlock()

	raw, err := s.upstream.postRawEapi(ctx, pathEmojiAllEapi, keyEmojiAllEapi, map[string]string{})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Emojis []struct {
				EmojiName   string `json:"emojiName"`
				Name        string `json:"name"`
				EmojiImgURL string `json:"emojiImgUrl"`
				PicID       int64  `json:"picId"`
				Vip         int    `json:"vip"`
			} `json:"emojis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid emojis response")
	}
	seen := make(map[string]struct{}, len(resp.Data.Emojis))
	out := make([]OfficialEmojiItem, 0, len(resp.Data.Emojis))
	for _, e := range resp.Data.Emojis {
		name := strings.TrimSpace(e.EmojiName)
		if name == "" {
			name = strings.TrimSpace(e.Name)
		}
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		url := strings.TrimSpace(e.EmojiImgURL)
		if url == "" && e.PicID > 0 {
			url = encryptNeteasePicID(e.PicID)
		}
		if url == "" {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, OfficialEmojiItem{
			Code: "[" + name + "]",
			Name: name,
			URL:  url,
			Vip:  e.Vip > 0,
		})
	}
	if len(out) > 0 {
		emojiCacheMu.Lock()
		emojiCache = make([]OfficialEmojiItem, len(out))
		copy(emojiCache, out)
		emojiCacheMu.Unlock()
	}
	return map[string]any{"emojis": out}, nil
}

func (s *Service) handleHotTopics(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Limit uint32 `json:"limit"`
	}
	_ = decodeOptionalObjectParams(params, &req)
	limit := req.Limit
	if limit == 0 {
		limit = 20
	}
	raw, err := s.upstream.postRawEapi(ctx, pathTopicRcmdEapi, keyTopicRcmdEapi, map[string]string{
		"limit":  formatUint32(limit),
		"offset": "0",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			PartRcmdTopics []struct {
				ID               flexID `json:"id"`
				Name             string `json:"name"`
				ParticipateCount int64  `json:"participateCount"`
				ReadCnt          string `json:"readCnt"`
			} `json:"partRcmdTopics"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid hot topics response")
	}
	topics := make([]TopicItem, 0, len(resp.Data.PartRcmdTopics))
	for _, h := range resp.Data.PartRcmdTopics {
		title := strings.TrimSpace(h.Name)
		if title == "" {
			continue
		}
		topics = append(topics, TopicItem{
			ID:               h.ID.clean(),
			Title:            title,
			ParticipateCount: h.ParticipateCount,
			ReadCnt:          strings.TrimSpace(h.ReadCnt),
		})
	}
	return map[string]any{"topics": topics}, nil
}

func (s *Service) handleSearchTopics(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Keyword string `json:"keyword"`
		Limit   uint32 `json:"limit"`
	}
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	kw := strings.TrimSpace(req.Keyword)
	if kw == "" {
		return map[string]any{"topics": []TopicItem{}}, nil
	}
	limit := req.Limit
	if limit == 0 {
		limit = 15
	}
	raw, err := s.upstream.postRawEapi(ctx, pathTopicSearchEapi, keyTopicSearchEapi, map[string]string{
		"s":      kw,
		"limit":  formatUint32(limit),
		"offset": "0",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result struct {
			Topics []struct {
				ID               flexID `json:"id"`
				ActID            flexID `json:"actId"`
				Title            string `json:"title"`
				ParticipateCount int64  `json:"participateCount"`
			} `json:"topics"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid search topics response")
	}
	topics := make([]TopicItem, 0, len(resp.Result.Topics))
	for _, h := range resp.Result.Topics {
		title := strings.TrimSpace(h.Title)
		if title == "" {
			continue
		}
		id := h.ActID.clean()
		if id == "" {
			id = h.ID.clean()
		}
		topics = append(topics, TopicItem{
			ID:               id,
			Title:            title,
			ParticipateCount: h.ParticipateCount,
		})
	}
	return map[string]any{"topics": topics}, nil
}

type TrackOnlineCountResult struct {
	Count           int64    `json:"count"`
	Text            string   `json:"text"`
	IntervalSeconds int64    `json:"interval_seconds"`
	Show            bool     `json:"show"`
	Avatars         []string `json:"avatars,omitempty"`
}

func (s *Service) handleTrackOnlineCount(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackID string `json:"track_id"`
		ID      string `json:"id"`
	}
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.TrackID)
	if id == "" {
		id = strings.TrimSpace(req.ID)
	}
	if id == "" {
		return TrackOnlineCountResult{}, nil
	}
	raw, err := s.upstream.postRawEapi(ctx, pathSongOnlineEapi, keySongOnlineEapi, map[string]string{
		"songId":  id,
		"songIds": "[" + id + "]",
	})
	if err != nil {
		return nil, err
	}
	type onlineUserVO struct {
		OnlineUserCnt int64  `json:"onlineUserCnt"`
		OnlineUserStr string `json:"onlineUserStr"`
	}
	type onlinePayload struct {
		OnlineUserCnt   int64                   `json:"onlineUserCnt"`
		OnlineUserStr   string                  `json:"onlineUserStr"`
		IntervalSeconds int64                   `json:"intervalSeconds"`
		ShowEntrance    *bool                   `json:"showEntrance"`
		OnlineUserMap   map[string]onlineUserVO `json:"onlineUserMap"`
		AvatarList      []string                `json:"avatarList"`
	}
	var resp struct {
		Data *onlinePayload `json:"data"`
		onlinePayload
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid online count response")
	}
	p := resp.onlinePayload
	if resp.Data != nil {
		p = *resp.Data
	}
	cnt := p.OnlineUserCnt
	text := strings.TrimSpace(p.OnlineUserStr)
	if vo, ok := p.OnlineUserMap[id]; ok {
		if cnt == 0 && vo.OnlineUserCnt > 0 {
			cnt = vo.OnlineUserCnt
		}
		if text == "" && strings.TrimSpace(vo.OnlineUserStr) != "" {
			text = strings.TrimSpace(vo.OnlineUserStr)
		}
	}
	if text == "" && cnt > 0 {
		text = fmt.Sprintf("%d人正在听", cnt)
	} else if text != "" && !strings.Contains(text, "听") {
		text = text + "人正在听"
	}
	interval := p.IntervalSeconds
	if interval < 45 {
		interval = 60
	}
	show := cnt > 0 || text != ""
	if p.ShowEntrance != nil && !*p.ShowEntrance && cnt == 0 {
		show = false
	}
	return TrackOnlineCountResult{
		Count:           cnt,
		Text:            text,
		IntervalSeconds: interval,
		Show:            show,
		Avatars:         p.AvatarList,
	}, nil
}

type OnlineListenerItem struct {
	UserID    string   `json:"user_id"`
	Nickname  string   `json:"nickname"`
	AvatarURL string   `json:"avatar_url"`
	Tags      []string `json:"tags"`
	RoomID    string   `json:"room_id,omitempty"`
	InRoom    bool     `json:"in_room"`
}

// extractOnlineUserAvatars parses /eapi/pl/count/song/onlineUser responses and
// turns the avatarList (URLs of users currently listening to this track) into
// anonymous OnlineListenerItem entries for the star-orbit wall. The endpoint
// only returns avatar URLs (no userId/nickname), so these are best-effort
// visual listeners.
func extractOnlineUserAvatars(raw []byte) []OnlineListenerItem {
	var resp struct {
		Code int `json:"code"`
		Data struct {
			OnlineUserCnt int64    `json:"onlineUserCnt"`
			AvatarList    []string `json:"avatarList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil
	}
	if resp.Code != 200 || len(resp.Data.AvatarList) == 0 {
		return nil
	}
	out := make([]OnlineListenerItem, 0, len(resp.Data.AvatarList))
	for i, av := range resp.Data.AvatarList {
		av = strings.TrimSpace(av)
		if av == "" {
			continue
		}
		out = append(out, OnlineListenerItem{
			UserID:    fmt.Sprintf("online_%d_%d", resp.Data.OnlineUserCnt, i),
			Nickname:  "",
			AvatarURL: av,
		})
	}
	return out
}

func extractListenerItems(raw []byte) []OnlineListenerItem {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil
	}
	var rawList []any
	collectList := func(v any) {
		if arr, ok := v.([]any); ok && len(arr) > len(rawList) {
			rawList = arr
		}
	}
	if data, ok := root["data"].(map[string]any); ok {
		for _, k := range []string{"list", "users", "matchList", "matchInfoList", "roomList", "rcmdList", "items"} {
			collectList(data[k])
		}
	} else {
		collectList(root["data"])
	}
	for _, k := range []string{"list", "users", "matchList", "roomList"} {
		collectList(root[k])
	}
	out := make([]OnlineListenerItem, 0, len(rawList))
	seen := make(map[string]struct{}, len(rawList))
	for _, entry := range rawList {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		userObj := m
		for _, uk := range []string{"user", "userInfo", "creator", "host", "owner", "profile"} {
			if sub, ok := m[uk].(map[string]any); ok {
				userObj = sub
				break
			}
		}
		uid := anyToCleanID(userObj["userId"])
		if uid == "" {
			uid = anyToCleanID(userObj["uid"])
		}
		if uid == "" {
			uid = anyToCleanID(m["userId"])
		}
		if uid == "" {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		nick := strings.TrimSpace(anyToString(userObj["nickname"]))
		if nick == "" {
			nick = strings.TrimSpace(anyToString(userObj["nickName"]))
		}
		avatar := strings.TrimSpace(anyToString(userObj["avatarUrl"]))
		if avatar == "" {
			avatar = strings.TrimSpace(anyToString(userObj["avatar"]))
		}
		var tags []string
		addTag := func(s string) {
			s = strings.TrimSpace(s)
			if s == "" || len(tags) >= 2 {
				return
			}
			for _, ex := range tags {
				if ex == s {
					return
				}
			}
			tags = append(tags, s)
		}
		for _, tk := range []string{"recommendReason", "reason", "subTitle", "desc", "tagText", "matchReason", "label"} {
			addTag(anyToString(m[tk]))
		}
		if arr, ok := m["tags"].([]any); ok {
			for _, t := range arr {
				if ts, ok := t.(string); ok {
					addTag(ts)
				} else if tm, ok := t.(map[string]any); ok {
					addTag(anyToString(tm["text"]))
					addTag(anyToString(tm["name"]))
				}
			}
		}
		if arr, ok := m["labels"].([]any); ok {
			for _, t := range arr {
				if ts, ok := t.(string); ok {
					addTag(ts)
				} else if tm, ok := t.(map[string]any); ok {
					addTag(anyToString(tm["text"]))
				}
			}
		}
		roomID := anyToCleanID(m["roomId"])
		if roomID == "" {
			if rm, ok := m["roomInfo"].(map[string]any); ok {
				roomID = anyToCleanID(rm["roomId"])
			}
		}
		seen[uid] = struct{}{}
		out = append(out, OnlineListenerItem{
			UserID:    uid,
			Nickname:  nick,
			AvatarURL: avatar,
			Tags:      tags,
			RoomID:    roomID,
			InRoom:    roomID != "",
		})
	}
	return out
}

func anyToString(v any) string {
	switch val := v.(type) {
	case string:
		return val
	default:
		return ""
	}
}

func anyToCleanID(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case float64:
		if val > 0 {
			return fmt.Sprintf("%.0f", val)
		}
	case int64:
		if val > 0 {
			return fmt.Sprintf("%d", val)
		}
	}
	return ""
}

func extractSimiUsers(raw []byte) []OnlineListenerItem {
	var resp struct {
		UserProfiles []struct {
			UserID          flexID `json:"userId"`
			Nickname        string `json:"nickname"`
			AvatarURL       string `json:"avatarUrl"`
			RecommendReason string `json:"recommendReason"`
			Signature       string `json:"signature"`
		} `json:"userprofiles"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil
	}
	out := make([]OnlineListenerItem, 0, len(resp.UserProfiles))
	for _, u := range resp.UserProfiles {
		uid := u.UserID.clean()
		if uid == "" {
			continue
		}
		var tags []string
		if r := strings.TrimSpace(u.RecommendReason); r != "" {
			tags = append(tags, r)
		}
		if sig := strings.TrimSpace(u.Signature); sig != "" && len(tags) < 2 {
			tags = append(tags, sig)
		}
		out = append(out, OnlineListenerItem{
			UserID:    uid,
			Nickname:  strings.TrimSpace(u.Nickname),
			AvatarURL: strings.TrimSpace(u.AvatarURL),
			Tags:      tags,
		})
	}
	return out
}

func (s *Service) handleTrackOnlineListeners(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackID string `json:"track_id"`
		ID      string `json:"id"`
		Offset  uint32 `json:"offset"`
	}
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.TrackID)
	if id == "" {
		id = strings.TrimSpace(req.ID)
	}
	if id == "" {
		return map[string]any{"listeners": []OnlineListenerItem{}}, nil
	}
	var items []OnlineListenerItem
	if req.Offset == 0 {
		// Primary source: /eapi/pl/count/song/onlineUser returns the avatar list of
		// people CURRENTLY listening to this exact track (verified live: songs with
		// 22 concurrent listeners return 22 real avatar URLs). This is the genuine
		// star-orbit "N people listening" data, available over the plain eapi channel
		// with no risk control. Avatars have no userId/nickname, so we surface them
		// as anonymous listener items for the orbit wall.
		if raw, err := s.upstream.postRawEapi(ctx, pathSongOnlineEapi, keySongOnlineEapi, map[string]string{
			"songId":  id,
			"songIds": "[" + id + "]",
		}); err == nil {
			items = extractOnlineUserAvatars(raw)
		}
	}
	if len(items) == 0 && req.Offset == 0 {
		if raw, err := s.upstream.postRawEapi(ctx, pathSongMatchList, keySongMatchList, map[string]string{
			"songId": id,
		}); err == nil {
			items = extractListenerItems(raw)
		}
	}
	if len(items) == 0 {
		items = s.fetchStealSquareCards(ctx, id)
	}
	if len(items) == 0 {
		// song/steal/card/square returns empty over the eapi channel (real data
		// requires the risk-controlled xeapi channel). Fall back to the no-risk
		// mutual-follows endpoint which returns real listeners with avatars.
		items = s.fetchMutualFollowListeners(ctx)
	}
	if len(items) == 0 {
		if raw, err := s.upstream.postRawWeapi(ctx, pathSimiUserWeapi, map[string]string{
			"songid": id,
			"limit":  "8",
			"offset": formatUint32(req.Offset),
		}); err == nil {
			items = extractSimiUsers(raw)
		}
	}
	if len(items) == 0 && req.Offset > 0 {
		if raw, err := s.upstream.postRawWeapi(ctx, pathSimiUserWeapi, map[string]string{
			"songid": id,
			"limit":  "8",
			"offset": "0",
		}); err == nil {
			items = extractSimiUsers(raw)
		}
	}
	if items == nil {
		items = []OnlineListenerItem{}
	}

	// Enrich with star-orbit avatar / vip / musician icon data where available.
	if len(items) > 0 {
		userIDs := make([]string, 0, len(items))
		for _, it := range items {
			if it.UserID != "" {
				userIDs = append(userIDs, it.UserID)
			}
		}
		if avatars := s.fetchStealUserAvatars(ctx, userIDs); len(avatars) > 0 {
			for i := range items {
				if items[i].AvatarURL == "" {
					if av, ok := avatars[items[i].UserID]; ok && av != "" {
						items[i].AvatarURL = av
					}
				}
			}
		}
	}

	return map[string]any{"listeners": items}, nil
}

// fetchStealSquareCards queries the official Android star-orbit (song-steal)
// endpoint /eapi/song/steal/card/square, which returns the listener cards and
// avatar data rendered on the "N people listening" page. Verified live to return
// code 200 with a real login cookie. Fields beyond userId/nickname/avatarUrl are
// tolerant because the RN bundle's exact response schema is only partially known.
func (s *Service) fetchStealSquareCards(ctx context.Context, id string) []OnlineListenerItem {
	raw, err := s.upstream.postRawStealEapi(ctx, pathStealCardSquareEapi, keyStealCardSquareEapi, map[string]any{
		"songId": id,
	})
	if err != nil {
		return nil
	}
	return extractStealCardItems(raw)
}

// fetchMutualFollowListeners queries the no-risk-control mutual-follows endpoint
// /eapi/listen/together/mutual/follows/get/v2, which returns the user's
// mutual-follow listeners with full profile info. Verified live to return real
// listener data (avatar, nickname, userId, online status, recommendReasons).
// This is the reliable fallback for the star-orbit listener list.
func (s *Service) fetchMutualFollowListeners(ctx context.Context) []OnlineListenerItem {
	raw, err := s.upstream.postRawEapi(ctx, pathMutualFollowsEapi, keyMutualFollowsEapi, map[string]string{})
	if err != nil {
		return nil
	}
	return extractMutualFollowItems(raw)
}

func extractMutualFollowItems(raw []byte) []OnlineListenerItem {
	var root struct {
		Code int `json:"code"`
		Data struct {
			MutualFollowLists []map[string]any `json:"mutualFollowLists"`
			AIRobots          []map[string]any `json:"aiRobots"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil
	}
	if root.Code != 200 {
		return nil
	}

	var out []OnlineListenerItem
	seen := make(map[string]struct{})
	appendList := func(list []map[string]any) {
		for _, entry := range list {
			info, _ := entry["userInfo"].(map[string]any)
			if info == nil {
				continue
			}
			uid := anyToCleanID(info["userId"])
			if uid == "" {
				continue
			}
			if _, dup := seen[uid]; dup {
				continue
			}
			seen[uid] = struct{}{}

			nick := strings.TrimSpace(anyToString(info["nickname"]))
			if nick == "" {
				nick = strings.TrimSpace(anyToString(entry["customNickname"]))
			}
			avatar := strings.TrimSpace(anyToString(info["avatarUrl"]))

			var tags []string
			addTag := func(v string) {
				v = strings.TrimSpace(v)
				if v == "" || len(tags) >= 3 {
					return
				}
				for _, ex := range tags {
					if ex == v {
						return
					}
				}
				tags = append(tags, v)
			}
			// recommendReasons is an array of strings like "在线"
			if arr, ok := entry["recommendReasons"].([]any); ok {
				for _, r := range arr {
					if rs, ok := r.(string); ok {
						addTag(rs)
					}
				}
			}
			// tag / tags fields (present on aiRobots)
			addTag(anyToString(entry["tag"]))
			if arr, ok := entry["tags"].([]any); ok {
				for _, t := range arr {
					if ts, ok := t.(string); ok {
						addTag(ts)
					}
				}
			}
			// description / listDescription as fallback tag
			if len(tags) == 0 {
				addTag(anyToString(entry["listDescription"]))
				addTag(anyToString(entry["description"]))
			}

			inRoom, _ := entry["inRoom"].(bool)
			out = append(out, OnlineListenerItem{
				UserID:    uid,
				Nickname:  nick,
				AvatarURL: avatar,
				Tags:      tags,
				InRoom:    inRoom,
			})
		}
	}
	appendList(root.Data.MutualFollowLists)
	appendList(root.Data.AIRobots)
	return out
}

// fetchStealUserAvatars queries /eapi/song/steal/user/icon and returns a
// userId -> avatar URL map so the caller can fill in missing avatars.
func (s *Service) fetchStealUserAvatars(ctx context.Context, userIDs []string) map[string]string {
	if len(userIDs) == 0 {
		return nil
	}
	raw, err := s.upstream.postRawStealEapi(ctx, pathStealUserIconEapi, keyStealUserIconEapi, map[string]any{
		"userIds": userIDs,
	})
	if err != nil {
		return nil
	}
	return extractStealUserAvatarURLs(raw)
}

func extractStealCardItems(raw []byte) []OnlineListenerItem {
	var root struct {
		Code int `json:"code"`
		Data struct {
			UserCardVOList []map[string]any `json:"userCardVOList"`
			AllUserIDList  []any            `json:"allUserIdList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil
	}
	if root.Code != 200 {
		return nil
	}
	out := make([]OnlineListenerItem, 0, len(root.Data.UserCardVOList))
	seen := make(map[string]struct{}, len(root.Data.UserCardVOList))
	for _, card := range root.Data.UserCardVOList {
		item := map[string]any(card)
		uid := anyToCleanID(item["userId"])
		if uid == "" {
			if user, ok := item["user"].(map[string]any); ok {
				uid = anyToCleanID(user["userId"])
			}
		}
		if uid == "" {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}

		nick := strings.TrimSpace(anyToString(item["nickname"]))
		if nick == "" {
			nick = strings.TrimSpace(anyToString(item["nickName"]))
		}
		avatar := strings.TrimSpace(anyToString(item["avatarUrl"]))
		if avatar == "" {
			avatar = strings.TrimSpace(anyToString(item["avatar"]))
		}

		var tags []string
		addTag := func(v string) {
			v = strings.TrimSpace(v)
			if v == "" || len(tags) >= 3 {
				return
			}
			for _, ex := range tags {
				if ex == v {
					return
				}
			}
			tags = append(tags, v)
		}
		for _, tk := range []string{"recommendReason", "reason", "subTitle", "desc", "tagText", "matchReason", "label", "commonLabel"} {
			addTag(anyToString(item[tk]))
		}
		if arr, ok := item["tags"].([]any); ok {
			for _, t := range arr {
				if ts, ok := t.(string); ok {
					addTag(ts)
				} else if tm, ok := t.(map[string]any); ok {
					addTag(anyToString(tm["text"]))
					addTag(anyToString(tm["name"]))
				}
			}
		}

		out = append(out, OnlineListenerItem{
			UserID:    uid,
			Nickname:  nick,
			AvatarURL: avatar,
			Tags:      tags,
		})
	}
	return out
}

// extractStealUserAvatarURLs maps userId -> avatar URL from the star-orbit
// user/icon endpoint. The endpoint's avatar field name is not fully confirmed,
// so several common candidates are probed.
func extractStealUserAvatarURLs(raw []byte) map[string]string {
	var root struct {
		Code int              `json:"code"`
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil
	}
	if root.Code != 200 || len(root.Data) == 0 {
		return nil
	}
	out := make(map[string]string, len(root.Data))
	for _, d := range root.Data {
		uid := anyToCleanID(d["userId"])
		if uid == "" {
			continue
		}
		for _, k := range []string{"avatarUrl", "avatar", "avatarImgUrl", "imgUrl", "icon"} {
			if v := strings.TrimSpace(anyToString(d[k])); v != "" {
				out[uid] = v
				break
			}
		}
	}
	return out
}
