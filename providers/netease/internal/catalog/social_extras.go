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
	Count           int64  `json:"count"`
	Text            string `json:"text"`
	IntervalSeconds int64  `json:"interval_seconds"`
	Show            bool   `json:"show"`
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
	}, nil
}
