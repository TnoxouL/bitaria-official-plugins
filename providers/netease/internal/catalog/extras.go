package catalog

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/rpc"
)

const (
	pathTrackChorus      = "/weapi/song/chorus"
	pathTrackRedCount    = "/weapi/song/red/count"
	pathTrackWikiEapi    = "/eapi/song/wiki/summary/get"
	keyTrackWikiEapi     = "/api/song/wiki/summary/get"
	pathCloudDelete      = "/weapi/cloud/del"
	pathCloudMatch       = "/weapi/cloud/match"
	pathAlbumSub         = "/weapi/album/sub"
	pathAlbumUnsub       = "/weapi/album/unsub"
	pathArtistSub        = "/weapi/artist/sub"
	pathArtistUnsub      = "/weapi/artist/unsub"
	pathSubbedAlbums     = "/weapi/album/sublist"
	pathSubbedArtists    = "/weapi/artist/sublist"
	pathPlayRecord       = "/weapi/v1/play/record"
	pathSearchSuggest    = "/weapi/search/suggest/web"
	pathSearchHotDetail  = "/weapi/search/hot/detail"
	pathSimiSong         = "/weapi/v1/discovery/simiSong"
	pathHighqualityList  = "/weapi/playlist/highquality/list"
	pathCommentDelete    = "/weapi/comment/delete"
	pathCommentReply     = "/weapi/v1/resource/comments/reply"
	pathUserFollowBase   = "/weapi/user/follow/"
	pathUserUnfollowBase = "/weapi/user/delfollow/"
	pathUserDetailBase   = "/weapi/v1/user/detail/"
	pathMlogMusicRcmd    = "/weapi/mlog/music/rcmd"
	pathHotTopics        = "/weapi/act/hot"
)

type ChorusSegment struct {
	StartMs uint64 `json:"start_ms"`
	EndMs   uint64 `json:"end_ms"`
}

type TrackChorusResult struct {
	TrackID string          `json:"track_id"`
	Chorus  []ChorusSegment `json:"chorus"`
}

type TrackRedCountResult struct {
	TrackID   string `json:"track_id"`
	Count     int64  `json:"count"`
	CountDesc string `json:"count_desc"`
}

type TrackWikiResult struct {
	TrackID   string   `json:"track_id"`
	Styles    []string `json:"styles"`
	Languages []string `json:"languages"`
	BPM       string   `json:"bpm"`
	Summary   string   `json:"summary"`
}

type PlayRecordEntry struct {
	PlayCount int64                 `json:"play_count"`
	Score     int64                 `json:"score"`
	Track     contract.TrackSummary `json:"track"`
}

type SearchSuggestResult struct {
	Songs     []contract.TrackSummary    `json:"songs"`
	Artists   []contract.ArtistSummary   `json:"artists"`
	Albums    []contract.AlbumSummary    `json:"albums"`
	Playlists []contract.PlaylistSummary `json:"playlists"`
}

type SearchHotItem struct {
	Keyword  string `json:"keyword"`
	Score    int64  `json:"score"`
	Content  string `json:"content"`
	IconType int    `json:"icon_type"`
}

type SearchUserItem struct {
	UserID        string  `json:"user_id"`
	Nickname      string  `json:"nickname"`
	AvatarURL     *string `json:"avatar_url"`
	Signature     string  `json:"signature"`
	Gender        int     `json:"gender"`
	Followed      bool    `json:"followed"`
	PlaylistCount uint32  `json:"playlist_count"`
	Followeds     uint32  `json:"followeds"`
}

func (s *Service) handleTrackChorus(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackID string `json:"track_id"`
		ID      string `json:"id"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := firstNonEmpty(req.TrackID, req.ID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "track_id must not be empty")
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathTrackChorus, map[string]string{
		"ids": "[" + id + "]",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code   int `json:"code"`
		Chorus []struct {
			StartTime int64 `json:"startTime"`
			EndTime   int64 `json:"endTime"`
		} `json:"chorus"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid chorus response")
	}
	out := make([]ChorusSegment, 0, len(resp.Chorus))
	for _, seg := range resp.Chorus {
		if seg.EndTime > seg.StartTime && seg.StartTime >= 0 {
			out = append(out, ChorusSegment{
				StartMs: uint64(seg.StartTime),
				EndMs:   uint64(seg.EndTime),
			})
		}
	}
	return TrackChorusResult{TrackID: id, Chorus: out}, nil
}

func (s *Service) handleTrackRedCount(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackID string `json:"track_id"`
		ID      string `json:"id"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := firstNonEmpty(req.TrackID, req.ID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "track_id must not be empty")
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathTrackRedCount, map[string]string{
		"songId": id,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Count     int64  `json:"count"`
			CountDesc string `json:"countDesc"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid red count response")
	}
	return TrackRedCountResult{
		TrackID:   id,
		Count:     resp.Data.Count,
		CountDesc: strings.TrimSpace(resp.Data.CountDesc),
	}, nil
}

func (s *Service) handleTrackWiki(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackID string `json:"track_id"`
		ID      string `json:"id"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := firstNonEmpty(req.TrackID, req.ID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "track_id must not be empty")
	}
	raw, err := s.upstream.postRawEapi(ctx, pathTrackWikiEapi, keyTrackWikiEapi, map[string]string{
		"songId": id,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Blocks []struct {
				Code      string `json:"code"`
				Creatives []struct {
					CreativeType string `json:"creativeType"`
					UIElement    struct {
						MainTitle struct {
							Title string `json:"title"`
						} `json:"mainTitle"`
						TextLinks []struct {
							Text string `json:"text"`
						} `json:"textLinks"`
					} `json:"uiElement"`
					Resources []struct {
						UIElement struct {
							MainTitle struct {
								Title string `json:"title"`
							} `json:"mainTitle"`
						} `json:"uiElement"`
					} `json:"resources"`
				} `json:"creatives"`
			} `json:"blocks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid wiki response")
	}
	res := TrackWikiResult{
		TrackID:   id,
		Styles:    make([]string, 0),
		Languages: make([]string, 0),
	}
	var summaryParts []string
	for _, blk := range resp.Data.Blocks {
		for _, cr := range blk.Creatives {
			title := strings.TrimSpace(cr.UIElement.MainTitle.Title)
			var values []string
			for _, link := range cr.UIElement.TextLinks {
				if t := strings.TrimSpace(link.Text); t != "" {
					values = append(values, t)
				}
			}
			for _, r := range cr.Resources {
				if t := strings.TrimSpace(r.UIElement.MainTitle.Title); t != "" {
					values = append(values, t)
				}
			}
			switch {
			case strings.Contains(title, "曲风") || cr.CreativeType == "songTag":
				res.Styles = append(res.Styles, values...)
			case strings.Contains(title, "语种"):
				res.Languages = append(res.Languages, values...)
			case strings.Contains(strings.ToUpper(title), "BPM"):
				if len(values) > 0 {
					res.BPM = values[0]
				}
			default:
				if title != "" && len(values) > 0 {
					summaryParts = append(summaryParts, title+": "+strings.Join(values, " / "))
				}
			}
		}
	}
	res.Summary = strings.Join(summaryParts, " · ")
	return res, nil
}

func (s *Service) handleCloudDelete(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackIDs []string `json:"track_ids"`
		TrackID  string   `json:"track_id"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(req.TrackIDs)+1)
	for _, raw := range req.TrackIDs {
		if cleaned := strings.TrimSpace(raw); cleaned != "" {
			ids = append(ids, cleaned)
		}
	}
	if cleaned := strings.TrimSpace(req.TrackID); cleaned != "" && len(ids) == 0 {
		ids = append(ids, cleaned)
	}
	if len(ids) == 0 {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "track_ids must not be empty")
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathCloudDelete, map[string]string{
		"songIds": "[" + strings.Join(ids, ",") + "]",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid cloud delete response")
	}
	return map[string]any{"ok": resp.Code == 200, "deleted": len(ids)}, nil
}

func (s *Service) handleCloudMatch(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		CloudTrackID  string `json:"cloud_track_id"`
		TargetTrackID string `json:"target_track_id"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	sid := strings.TrimSpace(req.CloudTrackID)
	asid := strings.TrimSpace(req.TargetTrackID)
	if sid == "" || asid == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "cloud_track_id and target_track_id are required")
	}
	uid, err := s.resolveCurrentUserID(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathCloudMatch, map[string]string{
		"uid":  uid,
		"sid":  sid,
		"asid": asid,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid cloud match response")
	}
	return map[string]any{"ok": resp.Code == 200}, nil
}

func (s *Service) handleAlbumSubscribe(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		AlbumID   string `json:"album_id"`
		Subscribe bool   `json:"subscribe"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.AlbumID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "album_id must not be empty")
	}
	path := pathAlbumUnsub
	if req.Subscribe {
		path = pathAlbumSub
	}
	raw, err := s.upstream.postRawWeapi(ctx, path, map[string]string{"id": id})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid album subscribe response")
	}
	return map[string]any{"ok": resp.Code == 200, "subscribed": req.Subscribe}, nil
}

func (s *Service) handleArtistSubscribe(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		ArtistID  string `json:"artist_id"`
		Subscribe bool   `json:"subscribe"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.ArtistID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "artist_id must not be empty")
	}
	path := pathArtistUnsub
	if req.Subscribe {
		path = pathArtistSub
	}
	raw, err := s.upstream.postRawWeapi(ctx, path, map[string]string{
		"artistId":  id,
		"artistIds": "[" + id + "]",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid artist subscribe response")
	}
	return map[string]any{"ok": resp.Code == 200, "subscribed": req.Subscribe}, nil
}

func (s *Service) handleSubscribedAlbums(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Limit  uint32 `json:"limit"`
		Offset uint32 `json:"offset"`
	}
	_ = decodeOptionalObjectParams(params, &req)
	limit := req.Limit
	if limit == 0 {
		limit = 30
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathSubbedAlbums, map[string]string{
		"limit":  formatUint32(limit),
		"offset": formatUint32(req.Offset),
		"total":  "true",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Count   uint32              `json:"count"`
		HasMore bool                `json:"hasMore"`
		Data    []upstreamAlbumItem `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid subscribed albums response")
	}
	albums := make([]contract.AlbumSummary, 0, len(resp.Data))
	for _, item := range resp.Data {
		if mapped, ok := mapUpstreamAlbumSummary(item); ok {
			albums = append(albums, mapped)
		}
	}
	return map[string]any{
		"albums":   albums,
		"total":    resp.Count,
		"has_more": resp.HasMore,
	}, nil
}

func (s *Service) handleSubscribedArtists(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Limit  uint32 `json:"limit"`
		Offset uint32 `json:"offset"`
	}
	_ = decodeOptionalObjectParams(params, &req)
	limit := req.Limit
	if limit == 0 {
		limit = 30
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathSubbedArtists, map[string]string{
		"limit":  formatUint32(limit),
		"offset": formatUint32(req.Offset),
		"total":  "true",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Count   uint32               `json:"count"`
		HasMore bool                 `json:"hasMore"`
		Data    []upstreamArtistItem `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid subscribed artists response")
	}
	artists := make([]contract.ArtistSummary, 0, len(resp.Data))
	for _, item := range resp.Data {
		if mapped, ok := mapUpstreamArtistSummary(item); ok {
			artists = append(artists, mapped)
		}
	}
	return map[string]any{
		"artists":  artists,
		"total":    resp.Count,
		"has_more": resp.HasMore,
	}, nil
}

func (s *Service) handlePlayRecord(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		UID  string `json:"uid"`
		Type int    `json:"type"`
	}
	_ = decodeOptionalObjectParams(params, &req)
	uid := strings.TrimSpace(req.UID)
	if uid == "" {
		resolved, err := s.resolveCurrentUserID(ctx)
		if err != nil {
			return nil, err
		}
		uid = resolved
	}
	recType := 1
	if req.Type == 0 {
		recType = 0
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathPlayRecord, map[string]string{
		"uid":  uid,
		"type": strconv.Itoa(recType),
	})
	if err != nil {
		return nil, err
	}
	type rawEntry struct {
		PlayCount int64        `json:"playCount"`
		Score     int64        `json:"score"`
		Song      upstreamSong `json:"song"`
	}
	var resp struct {
		WeekData []rawEntry `json:"weekData"`
		AllData  []rawEntry `json:"allData"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid play record response")
	}
	src := resp.WeekData
	if recType == 0 {
		src = resp.AllData
	}
	records := make([]PlayRecordEntry, 0, len(src))
	for _, item := range src {
		if track, ok := mapUpstreamSong(item.Song); ok {
			records = append(records, PlayRecordEntry{
				PlayCount: item.PlayCount,
				Score:     item.Score,
				Track:     track,
			})
		}
	}
	return map[string]any{"records": records, "type": recType}, nil
}

func (s *Service) handleSearchSuggest(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Keyword string `json:"keyword"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	kw := strings.TrimSpace(req.Keyword)
	if kw == "" {
		return SearchSuggestResult{
			Songs:     make([]contract.TrackSummary, 0),
			Artists:   make([]contract.ArtistSummary, 0),
			Albums:    make([]contract.AlbumSummary, 0),
			Playlists: make([]contract.PlaylistSummary, 0),
		}, nil
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathSearchSuggest, map[string]string{"s": kw})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result struct {
			Songs     []upstreamSong       `json:"songs"`
			Artists   []upstreamArtistItem `json:"artists"`
			Albums    []upstreamAlbumItem  `json:"albums"`
			Playlists []upstreamPlaylist   `json:"playlists"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid search suggest response")
	}
	artists := make([]contract.ArtistSummary, 0, len(resp.Result.Artists))
	for _, a := range resp.Result.Artists {
		if m, ok := mapUpstreamArtistSummary(a); ok {
			artists = append(artists, m)
		}
	}
	albums := make([]contract.AlbumSummary, 0, len(resp.Result.Albums))
	for _, al := range resp.Result.Albums {
		if m, ok := mapUpstreamAlbumSummary(al); ok {
			albums = append(albums, m)
		}
	}
	return SearchSuggestResult{
		Songs:     mapUpstreamSongs(resp.Result.Songs),
		Artists:   artists,
		Albums:    albums,
		Playlists: mapUpstreamPlaylists(resp.Result.Playlists),
	}, nil
}

func (s *Service) handleSearchHot(ctx context.Context, _ json.RawMessage) (any, error) {
	raw, err := s.upstream.postRawWeapi(ctx, pathSearchHotDetail, map[string]string{})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data []struct {
			SearchWord string `json:"searchWord"`
			Score      int64  `json:"score"`
			Content    string `json:"content"`
			IconType   int    `json:"iconType"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid search hot response")
	}
	items := make([]SearchHotItem, 0, len(resp.Data))
	for _, d := range resp.Data {
		kw := strings.TrimSpace(d.SearchWord)
		if kw == "" {
			continue
		}
		items = append(items, SearchHotItem{
			Keyword:  kw,
			Score:    d.Score,
			Content:  strings.TrimSpace(d.Content),
			IconType: d.IconType,
		})
	}
	return map[string]any{"items": items}, nil
}

func (s *Service) handleSimiTracks(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackID string `json:"track_id"`
		Limit   uint32 `json:"limit"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.TrackID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "track_id must not be empty")
	}
	limit := req.Limit
	if limit == 0 {
		limit = 10
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathSimiSong, map[string]string{
		"songid": id,
		"limit":  formatUint32(limit),
		"offset": "0",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Songs []upstreamSong `json:"songs"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid simi tracks response")
	}
	return map[string]any{"tracks": mapUpstreamSongs(resp.Songs)}, nil
}

func (s *Service) handleHighqualityPlaylists(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Category string `json:"category"`
		Limit    uint32 `json:"limit"`
		LastTime int64  `json:"last_time"`
	}
	_ = decodeOptionalObjectParams(params, &req)
	cat := strings.TrimSpace(req.Category)
	if cat == "" {
		cat = "全部"
	}
	limit := req.Limit
	if limit == 0 {
		limit = 20
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathHighqualityList, map[string]string{
		"cat":      cat,
		"limit":    formatUint32(limit),
		"lasttime": strconv.FormatInt(req.LastTime, 10),
		"total":    "true",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Playlists []upstreamPlaylist `json:"playlists"`
		LastTime  int64              `json:"lasttime"`
		More      bool               `json:"more"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid highquality playlists response")
	}
	return map[string]any{
		"playlists": mapUpstreamPlaylists(resp.Playlists),
		"last_time": resp.LastTime,
		"has_more":  resp.More,
	}, nil
}

func (s *Service) handleCommentDelete(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		ResourceType string `json:"resource_type"`
		ResourceID   string `json:"resource_id"`
		CommentID    string `json:"comment_id"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	threadID, err := buildCommentThreadID(req.ResourceType, req.ResourceID)
	if err != nil {
		return nil, err
	}
	cid := strings.TrimSpace(req.CommentID)
	if cid == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "comment_id must not be empty")
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathCommentDelete, map[string]string{
		"threadId":  threadID,
		"commentId": cid,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid comment delete response")
	}
	return map[string]any{"ok": resp.Code == 200}, nil
}

func (s *Service) handleCommentReply(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		ResourceType string `json:"resource_type"`
		ResourceID   string `json:"resource_id"`
		CommentID    string `json:"comment_id"`
		Content      string `json:"content"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	threadID, err := buildCommentThreadID(req.ResourceType, req.ResourceID)
	if err != nil {
		return nil, err
	}
	cid := strings.TrimSpace(req.CommentID)
	content := strings.TrimSpace(req.Content)
	if cid == "" || content == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "comment_id and content are required")
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathCommentReply, map[string]string{
		"threadId":  threadID,
		"commentId": cid,
		"content":   content,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code    int `json:"code"`
		Comment struct {
			CommentID flexID `json:"commentId"`
		} `json:"comment"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid comment reply response")
	}
	return map[string]any{
		"ok":         resp.Code == 200,
		"comment_id": resp.Comment.CommentID.clean(),
	}, nil
}

func (s *Service) handleSearchUsers(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Keyword string `json:"keyword"`
		Limit   uint32 `json:"limit"`
		Offset  uint32 `json:"offset"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	kw := strings.TrimSpace(req.Keyword)
	if kw == "" {
		return map[string]any{
			"users":    make([]SearchUserItem, 0),
			"total":    uint32(0),
			"has_more": false,
		}, nil
	}
	limit := req.Limit
	if limit == 0 {
		limit = 30
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathSearch, map[string]string{
		"s":      kw,
		"type":   "1002",
		"limit":  formatUint32(limit),
		"offset": formatUint32(req.Offset),
		"total":  "true",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result struct {
			UserprofileCount uint32 `json:"userprofileCount"`
			Userprofiles     []struct {
				UserID        flexID `json:"userId"`
				Nickname      string `json:"nickname"`
				AvatarURL     string `json:"avatarUrl"`
				Signature     string `json:"signature"`
				Gender        int    `json:"gender"`
				Followed      bool   `json:"followed"`
				PlaylistCount int64  `json:"playlistCount"`
				Followeds     int64  `json:"followeds"`
			} `json:"userprofiles"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid search users response")
	}
	users := make([]SearchUserItem, 0, len(resp.Result.Userprofiles))
	for _, u := range resp.Result.Userprofiles {
		uid := u.UserID.clean()
		if uid == "" {
			continue
		}
		users = append(users, SearchUserItem{
			UserID:        uid,
			Nickname:      strings.TrimSpace(u.Nickname),
			AvatarURL:     nonEmptyPtr(u.AvatarURL),
			Signature:     strings.TrimSpace(u.Signature),
			Gender:        u.Gender,
			Followed:      u.Followed,
			PlaylistCount: clampUint32(u.PlaylistCount),
			Followeds:     clampUint32(u.Followeds),
		})
	}
	hasMore := req.Offset+uint32(len(users)) < resp.Result.UserprofileCount
	return map[string]any{
		"users":    users,
		"total":    resp.Result.UserprofileCount,
		"has_more": hasMore,
	}, nil
}

func (s *Service) handleUserFollow(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		UserID string `json:"user_id"`
		Follow bool   `json:"follow"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	uid := strings.TrimSpace(req.UserID)
	if uid == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "user_id must not be empty")
	}
	path := pathUserUnfollowBase + uid
	if req.Follow {
		path = pathUserFollowBase + uid
	}
	raw, err := s.upstream.postRawWeapi(ctx, path, map[string]string{})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid user follow response")
	}
	return map[string]any{"ok": resp.Code == 200, "followed": req.Follow}, nil
}

type UserProfileDetail struct {
	UserID        string  `json:"user_id"`
	Nickname      string  `json:"nickname"`
	AvatarURL     *string `json:"avatar_url"`
	Signature     string  `json:"signature"`
	Gender        int     `json:"gender"`
	Level         int     `json:"level"`
	ListenSongs   int64   `json:"listen_songs"`
	PlaylistCount uint32  `json:"playlist_count"`
	Followeds     uint32  `json:"followeds"`
	Follows       uint32  `json:"follows"`
	Followed      bool    `json:"followed"`
}

type SongNoteItem struct {
	ID         string  `json:"id"`
	Text       string  `json:"text"`
	CoverURL   *string `json:"cover_url"`
	UserID     string  `json:"user_id"`
	Nickname   string  `json:"nickname"`
	AvatarURL  *string `json:"avatar_url"`
	LikedCount uint32  `json:"liked_count"`
	TimeMs     int64   `json:"time_ms"`
}

type HotTopicItem struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	ParticipateCount int64  `json:"participate_count"`
}

func (s *Service) handleUserProfile(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		UserID string `json:"user_id"`
	}
	_ = decodeOptionalObjectParams(params, &req)
	uid := strings.TrimSpace(req.UserID)
	if uid == "" {
		resolved, err := s.resolveCurrentUserID(ctx)
		if err != nil {
			return nil, err
		}
		uid = resolved
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathUserDetailBase+uid, map[string]string{})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code        int   `json:"code"`
		Level       int   `json:"level"`
		ListenSongs int64 `json:"listenSongs"`
		Profile     struct {
			UserID        flexID `json:"userId"`
			Nickname      string `json:"nickname"`
			AvatarURL     string `json:"avatarUrl"`
			Signature     string `json:"signature"`
			Gender        int    `json:"gender"`
			Followed      bool   `json:"followed"`
			PlaylistCount int64  `json:"playlistCount"`
			Followeds     int64  `json:"followeds"`
			Follows       int64  `json:"follows"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid user profile response")
	}
	resolvedID := resp.Profile.UserID.clean()
	if resolvedID == "" {
		resolvedID = uid
	}
	return UserProfileDetail{
		UserID:        resolvedID,
		Nickname:      strings.TrimSpace(resp.Profile.Nickname),
		AvatarURL:     nonEmptyPtr(resp.Profile.AvatarURL),
		Signature:     strings.TrimSpace(resp.Profile.Signature),
		Gender:        resp.Profile.Gender,
		Level:         resp.Level,
		ListenSongs:   resp.ListenSongs,
		PlaylistCount: clampUint32(resp.Profile.PlaylistCount),
		Followeds:     clampUint32(resp.Profile.Followeds),
		Follows:       clampUint32(resp.Profile.Follows),
		Followed:      resp.Profile.Followed,
	}, nil
}

func (s *Service) handleSongNotes(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TrackID string `json:"track_id"`
		Limit   uint32 `json:"limit"`
	}
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.TrackID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "track_id must not be empty")
	}
	limit := req.Limit
	if limit == 0 {
		limit = 20
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathMlogMusicRcmd, map[string]string{
		"id":       id,
		"songid":   id,
		"type":     "2",
		"limit":    formatUint32(limit),
		"rcmdType": "20",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Feeds []struct {
				ID       string `json:"id"`
				Resource struct {
					MlogBaseData struct {
						ID       string `json:"id"`
						Text     string `json:"text"`
						CoverURL string `json:"coverUrl"`
						PubTime  int64  `json:"pubTime"`
					} `json:"mlogBaseData"`
					MlogExtVO struct {
						LikedCount int64 `json:"likedCount"`
					} `json:"mlogExtVO"`
					UserProfile struct {
						UserID    flexID `json:"userId"`
						Nickname  string `json:"nickname"`
						AvatarURL string `json:"avatarUrl"`
					} `json:"userProfile"`
				} `json:"resource"`
			} `json:"feeds"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid song notes response")
	}
	notes := make([]SongNoteItem, 0, len(resp.Data.Feeds))
	for _, f := range resp.Data.Feeds {
		nid := firstNonEmpty(f.Resource.MlogBaseData.ID, f.ID)
		text := strings.TrimSpace(f.Resource.MlogBaseData.Text)
		if nid == "" && text == "" {
			continue
		}
		notes = append(notes, SongNoteItem{
			ID:         nid,
			Text:       text,
			CoverURL:   nonEmptyPtr(f.Resource.MlogBaseData.CoverURL),
			UserID:     f.Resource.UserProfile.UserID.clean(),
			Nickname:   strings.TrimSpace(f.Resource.UserProfile.Nickname),
			AvatarURL:  nonEmptyPtr(f.Resource.UserProfile.AvatarURL),
			LikedCount: clampUint32(f.Resource.MlogExtVO.LikedCount),
			TimeMs:     f.Resource.MlogBaseData.PubTime,
		})
	}
	return map[string]any{"notes": notes}, nil
}

func (s *Service) handleHotTopics(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		Limit uint32 `json:"limit"`
	}
	_ = decodeOptionalObjectParams(params, &req)
	limit := req.Limit
	if limit == 0 {
		limit = 15
	}
	raw, err := s.upstream.postRawWeapi(ctx, pathHotTopics, map[string]string{
		"limit":  formatUint32(limit),
		"offset": "0",
		"order":  "true",
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Hot []struct {
			ActID            flexID `json:"actId"`
			Title            string `json:"title"`
			ParticipateCount int64  `json:"participateCount"`
		} `json:"hot"`
		Data []struct {
			ActID            flexID `json:"actId"`
			Title            string `json:"title"`
			ParticipateCount int64  `json:"participateCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "invalid hot topics response")
	}
	items := resp.Hot
	if len(items) == 0 {
		items = resp.Data
	}
	topics := make([]HotTopicItem, 0, len(items))
	for _, h := range items {
		title := strings.TrimSpace(h.Title)
		if title == "" {
			continue
		}
		topics = append(topics, HotTopicItem{
			ID:               h.ActID.clean(),
			Title:            title,
			ParticipateCount: h.ParticipateCount,
		})
	}
	return map[string]any{"topics": topics}, nil
}
