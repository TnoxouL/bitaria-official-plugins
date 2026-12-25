package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

type TrackLikeParams struct {
	ID   string `json:"id"`
	Like bool   `json:"like"`
}

type LikedIDsParams struct {
	UID *string `json:"uid"`
}

type PlaylistSubscribeParams struct {
	ID        string `json:"id"`
	Subscribe bool   `json:"subscribe"`
}

type IntelligenceListParams struct {
	SongID      string  `json:"song_id"`
	PlaylistID  string  `json:"playlist_id"`
	StartSongID *string `json:"start_song_id"`
	Count       uint32  `json:"count"`
}

type ArtistDetailParams struct {
	ID    string `json:"id"`
	Limit uint32 `json:"limit"`
}

type AlbumDetailParams struct {
	ID string `json:"id"`
}

type RecentTracksParams struct {
	Limit uint32 `json:"limit"`
}

type SubscribedPodcastsParams struct {
	Limit  uint32 `json:"limit"`
	Offset uint32 `json:"offset"`
}

type CommentListParams struct {
	ResourceType string  `json:"resource_type"`
	ResourceID   string  `json:"resource_id"`
	Sort         string  `json:"sort"`
	PageNo       uint32  `json:"page_no"`
	PageSize     uint32  `json:"page_size"`
	Cursor       *string `json:"cursor"`
}

type CommentFloorParams struct {
	ResourceType    string `json:"resource_type"`
	ResourceID      string `json:"resource_id"`
	ParentCommentID string `json:"parent_comment_id"`
	Limit           uint32 `json:"limit"`
	TimeMs          int64  `json:"time_ms"`
}

type ActionResult struct {
	Ok bool `json:"ok"`
}

func (u *defaultNeteaseUpstream) likeTrack(
	ctx context.Context,
	id string,
	like bool,
) ([]byte, error) {
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathTrackLike,
		map[string]string{
			"trackId": id,
			"alg":     "itembased",
			"time":    "3",
			"like":    strconv.FormatBool(like),
		},
		[]*http.Cookie{
			{Name: "os", Value: "pc"},
			{Name: "appver", Value: "2.7.1.198277"},
		},
	)
}

func (u *defaultNeteaseUpstream) likedSongIDs(ctx context.Context, uid string) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathLikedIDs, map[string]string{
		"uid": uid,
	}, nil)
}

func (u *defaultNeteaseUpstream) subscribePlaylist(
	ctx context.Context,
	id string,
	subscribe bool,
) ([]byte, error) {
	endpoint := pathPlaylistUnsub
	if subscribe {
		endpoint = pathPlaylistSub
	}
	return u.postWeapi(ctx, defaultMainOrigin, endpoint, map[string]string{
		"id": id,
	}, nil)
}

func (u *defaultNeteaseUpstream) intelligenceList(
	ctx context.Context,
	songID string,
	playlistID string,
	startSongID string,
	count uint32,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathIntelligenceList, map[string]string{
		"songId":       songID,
		"type":         "fromPlayOne",
		"playlistId":   playlistID,
		"startMusicId": startSongID,
		"count":        formatUint32(count),
	}, nil)
}

func (u *defaultNeteaseUpstream) recommendPlaylists(ctx context.Context) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathRecommendRes, nil, nil)
}

func (u *defaultNeteaseUpstream) toplists(ctx context.Context) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathToplist, nil, nil)
}

func (u *defaultNeteaseUpstream) artistTopSongs(ctx context.Context, id string) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathArtistDetailBase+id, map[string]string{
		"id": id,
	}, nil)
}

func (u *defaultNeteaseUpstream) artistAlbums(
	ctx context.Context,
	id string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathArtistAlbumsBase+id,
		map[string]string{
			"limit":  formatUint32(limit),
			"offset": formatUint32(offset),
			"total":  "true",
		},
		[]*http.Cookie{{Name: "os", Value: "pc"}},
	)
}

func (u *defaultNeteaseUpstream) albumDetail(ctx context.Context, id string) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathAlbumDetailBase+id, nil, nil)
}

func (u *defaultNeteaseUpstream) recentTracks(ctx context.Context, limit uint32) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathRecentSongs, map[string]string{
		"limit": formatUint32(limit),
	}, nil)
}

func (u *defaultNeteaseUpstream) subscribedPodcasts(
	ctx context.Context,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathSubbedPodcasts, map[string]string{
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
		"order":  "true",
	}, nil)
}

func (u *defaultNeteaseUpstream) personalRoaming(ctx context.Context) ([]byte, error) {
	extInfo, _ := json.Marshal(map[string]any{
		"noAidjToAidj":         false,
		"lastRequestTimestamp": time.Now().UnixMilli(),
		"listenedTs":           false,
	})
	return u.postEapi(
		ctx,
		defaultMainOrigin,
		pathPersonalRoaming,
		pathPersonalRoamKey,
		map[string]string{"extInfo": string(extInfo)},
	)
}

func (u *defaultNeteaseUpstream) commentList(
	ctx context.Context,
	threadID string,
	sortType string,
	pageNo uint32,
	pageSize uint32,
	cursor string,
) ([]byte, error) {
	return u.postEapi(
		ctx,
		defaultMainOrigin,
		pathCommentList,
		pathCommentListKey,
		map[string]string{
			"threadId":  threadID,
			"pageNo":    formatUint32(pageNo),
			"showInner": "true",
			"pageSize":  formatUint32(pageSize),
			"cursor":    cursor,
			"sortType":  sortType,
		},
	)
}

func (u *defaultNeteaseUpstream) commentFloor(
	ctx context.Context,
	parentCommentID string,
	threadID string,
	limit uint32,
	timeMs int64,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathCommentFloor, map[string]string{
		"parentCommentId": parentCommentID,
		"threadId":        threadID,
		"limit":           formatUint32(limit),
		"time":            strconv.FormatInt(timeMs, 10),
	}, nil)
}

func (u *defaultNeteaseUpstream) songMusicDetail(
	ctx context.Context,
	songID string,
) ([]byte, error) {
	return u.postEapi(
		ctx,
		defaultMainOrigin,
		pathMusicDetail,
		pathMusicDetailKey,
		map[string]string{"songId": songID},
	)
}

func pcOSCookie() []*http.Cookie {
	return []*http.Cookie{{Name: "os", Value: "pc"}}
}

func buildPlaylistUpdateBatchForm(
	id string,
	name string,
	description *string,
) (map[string]string, error) {
	namePayload, err := json.Marshal(struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}{
		ID:   id,
		Name: name,
	})
	if err != nil {
		return nil, rpc.NewErrorf(
			contract.ErrCodeInternalError,
			"failed to encode playlist name update: %v",
			err,
		)
	}
	form := map[string]string{
		pathBatchPlaylistUpdateName: string(namePayload),
	}
	if description != nil {
		descPayload, err := json.Marshal(struct {
			ID   string `json:"id"`
			Desc string `json:"desc"`
		}{
			ID:   id,
			Desc: *description,
		})
		if err != nil {
			return nil, rpc.NewErrorf(
				contract.ErrCodeInternalError,
				"failed to encode playlist description update: %v",
				err,
			)
		}
		form[pathBatchPlaylistUpdateDesc] = string(descPayload)
	}
	return form, nil
}

func (u *defaultNeteaseUpstream) createPlaylist(
	ctx context.Context,
	name string,
	privacy string,
) ([]byte, error) {
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathPlaylistCreate,
		map[string]string{
			"name":    name,
			"privacy": privacy,
		},
		pcOSCookie(),
	)
}

func (u *defaultNeteaseUpstream) updatePlaylist(
	ctx context.Context,
	id string,
	name string,
	description *string,
) ([]byte, error) {
	form, err := buildPlaylistUpdateBatchForm(id, name, description)
	if err != nil {
		return nil, err
	}
	return u.postWeapi(ctx, defaultMainOrigin, pathWeapiBatch, form, pcOSCookie())
}

func (u *defaultNeteaseUpstream) deletePlaylist(ctx context.Context, id string) ([]byte, error) {
	return u.postWeapi(
		ctx,
		defaultMainOrigin,
		pathPlaylistRemove,
		map[string]string{"ids": "[" + id + "]"},
		pcOSCookie(),
	)
}

func (u *defaultNeteaseUpstream) manipulatePlaylistTracks(
	ctx context.Context,
	playlistID string,
	trackIDs []string,
	op string,
) ([]byte, error) {
	encodedIDs, err := json.Marshal(trackIDs)
	if err != nil {
		return nil, rpc.NewErrorf(
			contract.ErrCodeInternalError,
			"failed to encode track ids: %v",
			err,
		)
	}
	return u.postWeapiAllowing(
		ctx,
		defaultMainOrigin,
		pathPlaylistManipulate,
		map[string]string{
			"op":       op,
			"pid":      playlistID,
			"trackIds": string(encodedIDs),
			"imme":     "true",
		},
		pcOSCookie(),
		502,
	)
}

func (u *httpUpstream) likeTrack(ctx context.Context, id string, like bool) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathTrackLike, map[string]string{
		"trackId": id,
		"like":    strconv.FormatBool(like),
	})
}

func (u *httpUpstream) likedSongIDs(ctx context.Context, uid string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLikedIDs, map[string]string{"uid": uid})
}

func (u *httpUpstream) subscribePlaylist(
	ctx context.Context,
	id string,
	subscribe bool,
) ([]byte, error) {
	endpoint := pathPlaylistUnsub
	if subscribe {
		endpoint = pathPlaylistSub
	}
	return u.postForm(ctx, defaultMainOrigin, endpoint, map[string]string{"id": id})
}

func (u *httpUpstream) intelligenceList(
	ctx context.Context,
	songID string,
	playlistID string,
	startSongID string,
	count uint32,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathIntelligenceList, map[string]string{
		"songId":       songID,
		"playlistId":   playlistID,
		"startMusicId": startSongID,
		"count":        formatUint32(count),
	})
}

func (u *httpUpstream) recommendPlaylists(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathRecommendRes, nil)
}

func (u *httpUpstream) toplists(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathToplist, nil)
}

func (u *httpUpstream) artistTopSongs(ctx context.Context, id string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathArtistDetailBase+id, map[string]string{
		"id": id,
	})
}

func (u *httpUpstream) artistAlbums(
	ctx context.Context,
	id string,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathArtistAlbumsBase+id, map[string]string{
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
	})
}

func (u *httpUpstream) albumDetail(ctx context.Context, id string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathAlbumDetailBase+id, nil)
}

func (u *httpUpstream) recentTracks(ctx context.Context, limit uint32) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathRecentSongs, map[string]string{
		"limit": formatUint32(limit),
	})
}

func (u *httpUpstream) subscribedPodcasts(
	ctx context.Context,
	limit uint32,
	offset uint32,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathSubbedPodcasts, map[string]string{
		"limit":  formatUint32(limit),
		"offset": formatUint32(offset),
	})
}

func (u *httpUpstream) personalRoaming(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathPersonalRoaming, nil)
}

func (u *httpUpstream) commentList(
	ctx context.Context,
	threadID string,
	sortType string,
	pageNo uint32,
	pageSize uint32,
	cursor string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathCommentList, map[string]string{
		"threadId": threadID,
		"sortType": sortType,
		"pageNo":   formatUint32(pageNo),
		"pageSize": formatUint32(pageSize),
		"cursor":   cursor,
	})
}

func (u *httpUpstream) commentFloor(
	ctx context.Context,
	parentCommentID string,
	threadID string,
	limit uint32,
	timeMs int64,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathCommentFloor, map[string]string{
		"parentCommentId": parentCommentID,
		"threadId":        threadID,
		"limit":           formatUint32(limit),
		"time":            strconv.FormatInt(timeMs, 10),
	})
}

func (u *httpUpstream) songMusicDetail(ctx context.Context, songID string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathMusicDetail, map[string]string{
		"songId": songID,
	})
}

func (u *httpUpstream) createPlaylist(
	ctx context.Context,
	name string,
	privacy string,
) ([]byte, error) {
	return u.postFormWithCookiesAllowing(
		ctx,
		defaultMainOrigin,
		pathPlaylistCreate,
		map[string]string{
			"name":    name,
			"privacy": privacy,
		},
		pcOSCookie(),
	)
}

func (u *httpUpstream) updatePlaylist(
	ctx context.Context,
	id string,
	name string,
	description *string,
) ([]byte, error) {
	form, err := buildPlaylistUpdateBatchForm(id, name, description)
	if err != nil {
		return nil, err
	}
	return u.postFormWithCookiesAllowing(
		ctx,
		defaultMainOrigin,
		pathWeapiBatch,
		form,
		pcOSCookie(),
	)
}

func (u *httpUpstream) deletePlaylist(ctx context.Context, id string) ([]byte, error) {
	return u.postFormWithCookiesAllowing(
		ctx,
		defaultMainOrigin,
		pathPlaylistRemove,
		map[string]string{"ids": "[" + id + "]"},
		pcOSCookie(),
	)
}

func (u *httpUpstream) manipulatePlaylistTracks(
	ctx context.Context,
	playlistID string,
	trackIDs []string,
	op string,
) ([]byte, error) {
	encodedIDs, err := json.Marshal(trackIDs)
	if err != nil {
		return nil, rpc.NewErrorf(
			contract.ErrCodeInternalError,
			"failed to encode track ids: %v",
			err,
		)
	}
	return u.postFormWithCookiesAllowing(
		ctx,
		defaultMainOrigin,
		pathPlaylistManipulate,
		map[string]string{
			"op":       op,
			"pid":      playlistID,
			"trackIds": string(encodedIDs),
			"imme":     "true",
		},
		pcOSCookie(),
		502,
	)
}

func (s *Service) handleTrackLike(ctx context.Context, params json.RawMessage) (any, error) {
	var req TrackLikeParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.TrackLike(ctx, req)
}

func (s *Service) TrackLike(ctx context.Context, req TrackLikeParams) (ActionResult, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"track id must not be empty",
		)
	}
	if _, err := s.upstream.likeTrack(ctx, id, req.Like); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func (s *Service) handleLikedIDs(ctx context.Context, params json.RawMessage) (any, error) {
	var req LikedIDsParams
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.LikedIDs(ctx, req)
}

func (s *Service) LikedIDs(ctx context.Context, req LikedIDsParams) ([]string, error) {
	uid := ""
	if req.UID != nil {
		uid = strings.TrimSpace(*req.UID)
	}
	if uid == "" {
		resolvedUID, err := s.resolveCurrentUserID(ctx)
		if err != nil {
			return nil, err
		}
		uid = resolvedUID
	}
	body, err := s.upstream.likedSongIDs(ctx, uid)
	if err != nil {
		return nil, err
	}
	var env struct {
		IDs []flexID `json:"ids"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(env.IDs))
	for _, raw := range env.IDs {
		if id := raw.clean(); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) handlePlaylistSubscribe(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req PlaylistSubscribeParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PlaylistSubscribe(ctx, req)
}

func (s *Service) PlaylistSubscribe(
	ctx context.Context,
	req PlaylistSubscribeParams,
) (ActionResult, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"playlist id must not be empty",
		)
	}
	if _, err := s.upstream.subscribePlaylist(ctx, id, req.Subscribe); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func (s *Service) handleIntelligenceList(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req IntelligenceListParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.IntelligenceList(ctx, req)
}

func (s *Service) IntelligenceList(
	ctx context.Context,
	req IntelligenceListParams,
) ([]contract.TrackSummary, error) {
	songID := strings.TrimSpace(req.SongID)
	playlistID := strings.TrimSpace(req.PlaylistID)
	if songID == "" || playlistID == "" {
		return nil, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"song_id and playlist_id must not be empty",
		)
	}
	startID := songID
	if req.StartSongID != nil && strings.TrimSpace(*req.StartSongID) != "" {
		startID = strings.TrimSpace(*req.StartSongID)
	}
	count := req.Count
	if count == 0 {
		count = 1
	}
	body, err := s.upstream.intelligenceList(ctx, songID, playlistID, startID, count)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data []struct {
			SongInfo *upstreamSong `json:"songInfo"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	out := make([]contract.TrackSummary, 0, len(env.Data))
	for _, entry := range env.Data {
		if entry.SongInfo != nil {
			if mapped, ok := mapUpstreamSong(*entry.SongInfo); ok {
				out = append(out, mapped)
			}
		}
	}
	return out, nil
}

func (s *Service) handleRecommendPlaylists(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.RecommendPlaylists(ctx)
}

func (s *Service) RecommendPlaylists(ctx context.Context) ([]contract.PlaylistSummary, error) {
	body, err := s.upstream.recommendPlaylists(ctx)
	if err != nil {
		return nil, err
	}
	var env struct {
		Recommend []upstreamPlaylist `json:"recommend"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	return mapUpstreamPlaylists(env.Recommend), nil
}

func (s *Service) handleToplists(ctx context.Context, params json.RawMessage) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.Toplists(ctx)
}

func (s *Service) Toplists(ctx context.Context) ([]contract.PlaylistSummary, error) {
	body, err := s.upstream.toplists(ctx)
	if err != nil {
		return nil, err
	}
	var env struct {
		List []upstreamPlaylist `json:"list"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	return mapUpstreamPlaylists(env.List), nil
}

func (s *Service) handleArtistDetail(ctx context.Context, params json.RawMessage) (any, error) {
	var req ArtistDetailParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ArtistDetail(ctx, req)
}

func (s *Service) ArtistDetail(
	ctx context.Context,
	req ArtistDetailParams,
) (contract.ArtistDetail, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return contract.ArtistDetail{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"artist id must not be empty",
		)
	}
	topBody, err := s.upstream.artistTopSongs(ctx, id)
	if err != nil {
		return contract.ArtistDetail{}, err
	}
	var topEnv struct {
		Artist   upstreamArtistItem `json:"artist"`
		HotSongs []upstreamSong     `json:"hotSongs"`
	}
	if err := gateway.DecodeJSON(topBody, &topEnv); err != nil {
		return contract.ArtistDetail{}, err
	}
	artist, ok := mapUpstreamArtistSummary(topEnv.Artist)
	if !ok {
		artist = contract.ArtistSummary{ID: id}
	}
	albums := make([]contract.AlbumSummary, 0)
	limit := normalizeLimit(req.Limit)
	if albumBody, albumErr := s.upstream.artistAlbums(ctx, id, limit, 0); albumErr == nil {
		var albumEnv struct {
			HotAlbums []upstreamAlbumItem `json:"hotAlbums"`
		}
		if decErr := gateway.DecodeJSON(albumBody, &albumEnv); decErr == nil {
			for _, item := range albumEnv.HotAlbums {
				if mapped, ok := mapUpstreamAlbumSummary(item); ok {
					albums = append(albums, mapped)
				}
			}
		}
	}
	return contract.ArtistDetail{
		Artist:    artist,
		HotTracks: mapUpstreamSongs(topEnv.HotSongs),
		Albums:    albums,
	}, nil
}

func (s *Service) handleAlbumDetail(ctx context.Context, params json.RawMessage) (any, error) {
	var req AlbumDetailParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.AlbumDetail(ctx, req)
}

func (s *Service) AlbumDetail(
	ctx context.Context,
	req AlbumDetailParams,
) (contract.AlbumDetail, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return contract.AlbumDetail{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"album id must not be empty",
		)
	}
	body, err := s.upstream.albumDetail(ctx, id)
	if err != nil {
		return contract.AlbumDetail{}, err
	}
	var env struct {
		Album upstreamAlbumItem `json:"album"`
		Songs []upstreamSong    `json:"songs"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.AlbumDetail{}, err
	}
	summary, ok := mapUpstreamAlbumSummary(env.Album)
	if !ok {
		summary = contract.AlbumSummary{ID: id, Artists: make([]string, 0)}
	}
	tracks := mapUpstreamSongs(env.Songs)
	if summary.TrackCount == 0 {
		summary.TrackCount = uint32(len(tracks))
	}
	return contract.AlbumDetail{
		Summary:     summary,
		Description: nonEmptyPtr(env.Album.Description),
		Tracks:      tracks,
	}, nil
}

func (s *Service) handleRecentTracks(ctx context.Context, params json.RawMessage) (any, error) {
	var req RecentTracksParams
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.RecentTracks(ctx, req)
}

func (s *Service) RecentTracks(
	ctx context.Context,
	req RecentTracksParams,
) ([]contract.TrackSummary, error) {
	limit := req.Limit
	if limit == 0 {
		limit = 100
	}
	body, err := s.upstream.recentTracks(ctx, limit)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data struct {
			List []struct {
				Data *upstreamSong `json:"data"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	out := make([]contract.TrackSummary, 0, len(env.Data.List))
	for _, entry := range env.Data.List {
		if entry.Data != nil {
			if mapped, ok := mapUpstreamSong(*entry.Data); ok {
				out = append(out, mapped)
			}
		}
	}
	return out, nil
}

func (s *Service) handleSubscribedPodcasts(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req SubscribedPodcastsParams
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.SubscribedPodcasts(ctx, req)
}

func (s *Service) SubscribedPodcasts(
	ctx context.Context,
	req SubscribedPodcastsParams,
) ([]contract.PlaylistSummary, error) {
	limit := normalizeLimit(req.Limit)
	body, err := s.upstream.subscribedPodcasts(ctx, limit, req.Offset)
	if err != nil {
		return nil, err
	}
	var env struct {
		DjRadios []upstreamDjRadio `json:"djRadios"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	out := make([]contract.PlaylistSummary, 0, len(env.DjRadios))
	for _, radio := range env.DjRadios {
		if mapped, ok := mapUpstreamDjRadio(radio); ok {
			out = append(out, mapped)
		}
	}
	return out, nil
}

func (s *Service) handlePersonalRoaming(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.PersonalRoaming(ctx)
}

func (s *Service) PersonalRoaming(ctx context.Context) ([]contract.TrackSummary, error) {
	body, err := s.upstream.personalRoaming(ctx)
	if err != nil {
		return s.PersonalFM(ctx)
	}
	var env struct {
		Data struct {
			AiDjResources []struct {
				Value struct {
					SongData *upstreamSong `json:"songData"`
					Song     *upstreamSong `json:"song"`
					SongInfo *upstreamSong `json:"songInfo"`
				} `json:"value"`
			} `json:"aiDjResources"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return s.PersonalFM(ctx)
	}
	out := make([]contract.TrackSummary, 0, len(env.Data.AiDjResources))
	for _, res := range env.Data.AiDjResources {
		candidate := res.Value.SongData
		if candidate == nil {
			candidate = res.Value.Song
		}
		if candidate == nil {
			candidate = res.Value.SongInfo
		}
		if candidate != nil {
			if mapped, ok := mapUpstreamSong(*candidate); ok {
				out = append(out, mapped)
			}
		}
	}
	if len(out) == 0 {
		return s.PersonalFM(ctx)
	}
	return out, nil
}
