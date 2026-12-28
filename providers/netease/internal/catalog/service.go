package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

const DefaultPageLimit uint32 = 30

type Option func(*serviceConfig)

type serviceConfig struct {
	baseURL    string
	httpClient *http.Client
	transport  http.RoundTripper
}

func WithBaseURL(baseURL string) Option {
	return func(cfg *serviceConfig) {
		cfg.baseURL = baseURL
	}
}

func WithHTTPClient(client *http.Client) Option {
	return func(cfg *serviceConfig) {
		cfg.httpClient = client
	}
}

func WithRoundTripper(rt http.RoundTripper) Option {
	return func(cfg *serviceConfig) {
		cfg.transport = rt
	}
}

type Service struct {
	jar      *gateway.SessionCookieJar
	upstream upstreamCaller
}

func NewService(jar *gateway.SessionCookieJar, opts ...Option) *Service {
	var cfg serviceConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	targetJar := jar
	if targetJar == nil {
		if strings.TrimSpace(cfg.baseURL) != "" || cfg.httpClient != nil || cfg.transport != nil {
			targetJar = gateway.NewSessionCookieJar()
		} else {
			targetJar = gateway.InitGlobalJar()
		}
	}
	var caller upstreamCaller
	if strings.TrimSpace(cfg.baseURL) != "" || cfg.httpClient != nil || cfg.transport != nil {
		caller = newHTTPUpstream(cfg.baseURL, cfg.httpClient, cfg.transport, targetJar)
	} else {
		caller = newDefaultNeteaseUpstream(targetJar)
	}
	return &Service{
		jar:      targetJar,
		upstream: caller,
	}
}

func RegisterHandlers(srv *rpc.Server, jar *gateway.SessionCookieJar) {
	if srv == nil {
		return
	}
	NewService(jar).Register(srv)
}

func (s *Service) Register(srv *rpc.Server) {
	if srv == nil || s == nil {
		return
	}
	srv.Register("catalog.search", s.handleSearch)
	srv.Register("catalog.user_playlists", s.handleUserPlaylists)
	srv.Register("catalog.playlist_detail", s.handlePlaylistDetail)
	srv.Register("catalog.daily_recommend", s.handleDailyRecommend)
	srv.Register("catalog.personal_fm", s.handlePersonalFM)
	srv.Register("track.scrobble", s.handleScrobble)
	srv.Register("catalog.cloud_tracks", s.handleCloudTracks)
	srv.Register("catalog.cloud_upload", s.handleCloudUpload)
	srv.Register("catalog.podcast_episodes", s.handlePodcastEpisodes)
	srv.Register("lyric.get", s.handleLyricGet)
	srv.Register("track.like", s.handleTrackLike)
	srv.Register("catalog.liked_ids", s.handleLikedIDs)
	srv.Register("playlist.subscribe", s.handlePlaylistSubscribe)
	srv.Register("catalog.intelligence_list", s.handleIntelligenceList)
	srv.Register("catalog.recommend_playlists", s.handleRecommendPlaylists)
	srv.Register("catalog.toplists", s.handleToplists)
	srv.Register("catalog.artist_detail", s.handleArtistDetail)
	srv.Register("catalog.album_detail", s.handleAlbumDetail)
	srv.Register("catalog.recent_tracks", s.handleRecentTracks)
	srv.Register("catalog.subscribed_podcasts", s.handleSubscribedPodcasts)
	srv.Register("catalog.personal_roaming", s.handlePersonalRoaming)
	srv.Register("comment.list", s.handleCommentList)
	srv.Register("comment.add", s.handleCommentAdd)
	srv.Register("comment.like", s.handleCommentLike)
	srv.Register("comment.floor", s.handleCommentFloor)
	srv.Register("track.available_qualities", s.handleTrackQualities)
	srv.Register("playlist.create", s.handlePlaylistCreate)
	srv.Register("playlist.update", s.handlePlaylistUpdate)
	srv.Register("playlist.delete", s.handlePlaylistDelete)
	srv.Register("playlist.tracks_modify", s.handlePlaylistTracksModify)
	srv.Register("catalog.personal_fm_mode", s.handlePersonalFmMode)
	srv.Register("catalog.fm_trash", s.handleFmTrash)
	srv.Register("listen_together.status", s.handleListenTogetherStatus)
	srv.Register("listen_together.room_create", s.handleListenTogetherRoomCreate)
	srv.Register("listen_together.room_check", s.handleListenTogetherRoomCheck)
	srv.Register("listen_together.accept", s.handleListenTogetherAccept)
	srv.Register("listen_together.heartbeat", s.handleListenTogetherHeartbeat)
	srv.Register("listen_together.play_command", s.handleListenTogetherPlayCommand)
	srv.Register("listen_together.sync_list_command", s.handleListenTogetherSyncListCommand)
	srv.Register("listen_together.sync_playlist_get", s.handleListenTogetherSyncPlaylistGet)
	srv.Register("listen_together.end", s.handleListenTogetherEnd)
	srv.Register("listen_together.multi_status", s.handleMultiLtStatus)
	srv.Register("listen_together.multi_create", s.handleMultiLtCreate)
	srv.Register("listen_together.multi_join", s.handleMultiLtJoin)
	srv.Register("listen_together.multi_heartbeat", s.handleMultiLtHeartbeat)
	srv.Register("listen_together.multi_operate", s.handleMultiLtOperate)
	srv.Register("listen_together.multi_exit", s.handleMultiLtExit)
	srv.Register("listen_together.multi_chat_history", s.handleMultiLtChatHistory)
	srv.Register("listen_together.multi_chat_send", s.handleMultiLtChatSend)
	srv.Register("track.chorus", s.handleTrackChorus)
	srv.Register("track.red_count", s.handleTrackRedCount)
	srv.Register("track.wiki", s.handleTrackWiki)
	srv.Register("catalog.cloud_delete", s.handleCloudDelete)
	srv.Register("catalog.cloud_match", s.handleCloudMatch)
	srv.Register("album.subscribe", s.handleAlbumSubscribe)
	srv.Register("artist.subscribe", s.handleArtistSubscribe)
	srv.Register("catalog.subscribed_albums", s.handleSubscribedAlbums)
	srv.Register("catalog.subscribed_artists", s.handleSubscribedArtists)
	srv.Register("catalog.play_record", s.handlePlayRecord)
	srv.Register("catalog.search_suggest", s.handleSearchSuggest)
	srv.Register("catalog.search_hot", s.handleSearchHot)
	srv.Register("catalog.simi_tracks", s.handleSimiTracks)
	srv.Register("catalog.highquality_playlists", s.handleHighqualityPlaylists)
	srv.Register("comment.delete", s.handleCommentDelete)
	srv.Register("comment.reply", s.handleCommentReply)
	srv.Register("catalog.search_users", s.handleSearchUsers)
	srv.Register("user.follow", s.handleUserFollow)
	srv.Register("catalog.user_profile", s.handleUserProfile)
	srv.Register("catalog.song_notes", s.handleSongNotes)
	srv.Register("catalog.hot_topics", s.handleHotTopics)
	srv.Register("catalog.search_topics", s.handleSearchTopics)
	srv.Register("catalog.emojis", s.handleEmojis)
	srv.Register("track.online_count", s.handleTrackOnlineCount)
	srv.Register("track.online_listeners", s.handleTrackOnlineListeners)
	srv.Register("listen_together.mutual_follows", s.handleMutualFollows)
	srv.Register("listen_together.song_match_start", s.handleSongMatchStart)
	srv.Register("listen_together.song_match_cancel", s.handleSongMatchCancel)
	srv.Register("listen_together.multi_match_start", s.handleMultiMatchStart)
	srv.Register("listen_together.multi_match_cancel", s.handleMultiMatchCancel)
}

type SearchParams struct {
	Keywords string `json:"keywords"`
	Category string `json:"category"`
	Limit    uint32 `json:"limit"`
	Offset   uint32 `json:"offset"`
}

type UserPlaylistsParams struct {
	UID    *string `json:"uid"`
	Limit  uint32  `json:"limit"`
	Offset uint32  `json:"offset"`
}

type PlaylistDetailParams struct {
	ID string `json:"id"`
}

type ScrobbleParams struct {
	ID            string `json:"id"`
	SourceID      string `json:"source_id"`
	PlayedSeconds uint64 `json:"played_seconds"`
}

type ScrobbleResult struct {
	Ok bool `json:"ok"`
}

type CloudTracksParams struct {
	Limit  uint32 `json:"limit"`
	Offset uint32 `json:"offset"`
}

type PodcastEpisodesParams struct {
	RadioID string `json:"radio_id"`
	Limit   uint32 `json:"limit"`
	Offset  uint32 `json:"offset"`
}

type LyricGetParams struct {
	ID      string `json:"id"`
	IsCloud bool   `json:"is_cloud"`
}

func (s *Service) handleSearch(ctx context.Context, params json.RawMessage) (any, error) {
	var req SearchParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.Search(ctx, req)
}

func (s *Service) Search(ctx context.Context, req SearchParams) (contract.SearchPage, error) {
	keywords := strings.TrimSpace(req.Keywords)
	if keywords == "" {
		return contract.SearchPage{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"keywords must not be empty",
		)
	}
	category, err := contract.ValidateSearchCategory(req.Category)
	if err != nil {
		return contract.SearchPage{}, rpc.NewError(contract.ErrCodeInvalidParams, err.Error())
	}
	limit := normalizeLimit(req.Limit)
	typeCode := searchCategoryToNeteaseType(category)

	body, err := s.upstream.search(ctx, keywords, typeCode, limit, req.Offset)
	if err != nil {
		return contract.SearchPage{}, err
	}
	return parseSearchResponse(body, category, req.Offset)
}

func searchCategoryToNeteaseType(category string) string {
	switch category {
	case contract.SearchCategoryTrack:
		return "1"
	case contract.SearchCategoryAlbum:
		return "10"
	case contract.SearchCategoryArtist:
		return "100"
	case contract.SearchCategoryPlaylist:
		return "1000"
	case contract.SearchCategoryPodcast:
		return "1009"
	default:
		return "1"
	}
}

type upstreamSearchEnvelope struct {
	Result struct {
		Songs           []upstreamSong       `json:"songs"`
		SongCount       int64                `json:"songCount"`
		Playlists       []upstreamPlaylist   `json:"playlists"`
		PlaylistCount   int64                `json:"playlistCount"`
		Albums          []upstreamAlbumItem  `json:"albums"`
		AlbumCount      int64                `json:"albumCount"`
		Artists         []upstreamArtistItem `json:"artists"`
		ArtistCount     int64                `json:"artistCount"`
		DjRadios        []upstreamDjRadio    `json:"djRadios"`
		DjRadiosCount   int64                `json:"djRadiosCount"`
		DjPrograms      []upstreamDjProgram  `json:"djPrograms"`
		Programs        []upstreamDjProgram  `json:"programs"`
		DjProgramsCount int64                `json:"djProgramsCount"`
		ProgramCount    int64                `json:"programCount"`
		HasMore         *bool                `json:"hasMore"`
	} `json:"result"`
}

func parseSearchResponse(
	body []byte,
	category string,
	offset uint32,
) (contract.SearchPage, error) {
	var env upstreamSearchEnvelope
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.SearchPage{}, err
	}
	page := contract.SearchPage{
		Tracks:    make([]contract.TrackSummary, 0),
		Playlists: make([]contract.PlaylistSummary, 0),
	}
	var itemCount int
	switch category {
	case contract.SearchCategoryTrack:
		page.Tracks = mapUpstreamSongs(env.Result.Songs)
		page.Total = clampUint32(env.Result.SongCount)
		itemCount = len(page.Tracks)
	case contract.SearchCategoryPlaylist:
		page.Playlists = mapUpstreamPlaylists(env.Result.Playlists)
		page.Total = clampUint32(env.Result.PlaylistCount)
		itemCount = len(page.Playlists)
	case contract.SearchCategoryAlbum:
		for _, item := range env.Result.Albums {
			if mapped, ok := mapUpstreamAlbumAsPlaylist(item); ok {
				page.Playlists = append(page.Playlists, mapped)
			}
		}
		page.Total = clampUint32(env.Result.AlbumCount)
		itemCount = len(page.Playlists)
	case contract.SearchCategoryArtist:
		for _, item := range env.Result.Artists {
			if mapped, ok := mapUpstreamArtistAsPlaylist(item); ok {
				page.Playlists = append(page.Playlists, mapped)
			}
		}
		page.Total = clampUint32(env.Result.ArtistCount)
		itemCount = len(page.Playlists)
	case contract.SearchCategoryPodcast:
		for _, radio := range env.Result.DjRadios {
			if mapped, ok := mapUpstreamDjRadio(radio); ok {
				page.Playlists = append(page.Playlists, mapped)
			}
		}
		rawPrograms := env.Result.DjPrograms
		if len(rawPrograms) == 0 {
			rawPrograms = env.Result.Programs
		}
		for _, prog := range rawPrograms {
			if mapped, ok := mapUpstreamDjProgram(prog); ok {
				page.Tracks = append(page.Tracks, mapped)
			}
		}
		total := env.Result.DjRadiosCount
		if total <= 0 {
			total = env.Result.DjProgramsCount
		}
		if total <= 0 {
			total = env.Result.ProgramCount
		}
		page.Total = clampUint32(total)
		itemCount = len(page.Playlists) + len(page.Tracks)
	}
	if env.Result.HasMore != nil {
		page.HasMore = *env.Result.HasMore
	} else {
		page.HasMore = itemCount > 0 && uint64(offset)+uint64(itemCount) < uint64(page.Total)
	}
	return page, nil
}

func (s *Service) handleUserPlaylists(ctx context.Context, params json.RawMessage) (any, error) {
	var req UserPlaylistsParams
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.UserPlaylists(ctx, req)
}

func (s *Service) UserPlaylists(
	ctx context.Context,
	req UserPlaylistsParams,
) ([]contract.PlaylistSummary, error) {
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
	limit := normalizeLimit(req.Limit)
	body, err := s.upstream.userPlaylists(ctx, uid, limit, req.Offset)
	if err != nil {
		return nil, err
	}
	var env struct {
		Playlist []upstreamPlaylist `json:"playlist"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	return mapUpstreamPlaylists(env.Playlist), nil
}

func (s *Service) resolveCurrentUserID(ctx context.Context) (string, error) {
	body, err := s.upstream.accountInfo(ctx)
	if err != nil {
		return "", err
	}
	var env struct {
		UserID  flexID `json:"userId"`
		Profile *struct {
			UserID flexID `json:"userId"`
		} `json:"profile"`
		Account *struct {
			ID flexID `json:"id"`
		} `json:"account"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return "", err
	}
	var resolved string
	if env.Profile != nil {
		resolved = env.Profile.UserID.clean()
	}
	if resolved == "" && env.Account != nil {
		resolved = env.Account.ID.clean()
	}
	if resolved == "" {
		resolved = env.UserID.clean()
	}
	if resolved == "" {
		return "", rpc.NewError(
			contract.ErrCodeNeedLogin,
			"logged-in netease account required to resolve user playlists",
		)
	}
	return resolved, nil
}

func (s *Service) handleDailyRecommend(ctx context.Context, params json.RawMessage) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.DailyRecommend(ctx)
}

func (s *Service) DailyRecommend(ctx context.Context) ([]contract.TrackSummary, error) {
	body, err := s.upstream.recommendSongs(ctx)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data struct {
			DailySongs []upstreamSong `json:"dailySongs"`
		} `json:"data"`
		Recommend []upstreamSong `json:"recommend"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	songs := env.Data.DailySongs
	if len(songs) == 0 {
		songs = env.Recommend
	}
	return mapUpstreamSongs(songs), nil
}

func (s *Service) handlePersonalFM(ctx context.Context, params json.RawMessage) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.PersonalFM(ctx)
}

func (s *Service) PersonalFM(ctx context.Context) ([]contract.TrackSummary, error) {
	body, err := s.upstream.personalFM(ctx)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data []upstreamSong `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	return mapUpstreamSongs(env.Data), nil
}

func (s *Service) handleScrobble(ctx context.Context, params json.RawMessage) (any, error) {
	var req ScrobbleParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.Scrobble(ctx, req)
}

func (s *Service) Scrobble(ctx context.Context, req ScrobbleParams) (ScrobbleResult, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return ScrobbleResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"track id must not be empty",
		)
	}
	sourceID := strings.TrimSpace(req.SourceID)
	if sourceID == "" {
		return ScrobbleResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"source_id must not be empty",
		)
	}
	played := int64(math.MaxInt64)
	if req.PlayedSeconds <= uint64(math.MaxInt64) {
		played = int64(req.PlayedSeconds)
	}
	if _, err := s.upstream.scrobble(ctx, id, sourceID, played); err != nil {
		return ScrobbleResult{}, err
	}
	return ScrobbleResult{Ok: true}, nil
}

func (s *Service) handleCloudTracks(ctx context.Context, params json.RawMessage) (any, error) {
	var req CloudTracksParams
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.CloudTracks(ctx, req)
}

func (s *Service) CloudTracks(
	ctx context.Context,
	req CloudTracksParams,
) (contract.SearchPage, error) {
	limit := normalizeLimit(req.Limit)
	body, err := s.upstream.userCloud(ctx, limit, req.Offset)
	if err != nil {
		return contract.SearchPage{}, err
	}
	var env struct {
		Count   int64                `json:"count"`
		HasMore *bool                `json:"hasMore"`
		Data    []upstreamCloudEntry `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.SearchPage{}, err
	}
	tracks := make([]contract.TrackSummary, 0, len(env.Data))
	for _, entry := range env.Data {
		if mapped, ok := mapUpstreamCloudEntry(entry); ok {
			tracks = append(tracks, mapped)
		}
	}
	total := clampUint32(env.Count)
	hasMore := false
	if env.HasMore != nil {
		hasMore = *env.HasMore
	} else {
		hasMore = len(tracks) > 0 && uint64(req.Offset)+uint64(len(tracks)) < uint64(total)
	}
	return contract.SearchPage{
		Tracks:    tracks,
		Playlists: make([]contract.PlaylistSummary, 0),
		Total:     total,
		HasMore:   hasMore,
	}, nil
}

func (s *Service) handlePodcastEpisodes(ctx context.Context, params json.RawMessage) (any, error) {
	var req PodcastEpisodesParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PodcastEpisodes(ctx, req)
}

func (s *Service) PodcastEpisodes(
	ctx context.Context,
	req PodcastEpisodesParams,
) ([]contract.TrackSummary, error) {
	radioID := strings.TrimSpace(req.RadioID)
	if radioID == "" {
		return nil, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"radio_id must not be empty",
		)
	}
	limit := normalizeLimit(req.Limit)
	body, err := s.upstream.djProgram(ctx, radioID, limit, req.Offset)
	if err != nil {
		return nil, err
	}
	var env struct {
		Programs []upstreamDjProgram `json:"programs"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	out := make([]contract.TrackSummary, 0, len(env.Programs))
	for _, prog := range env.Programs {
		if mapped, ok := mapUpstreamDjProgram(prog); ok {
			out = append(out, mapped)
		}
	}
	return out, nil
}

func normalizeLimit(limit uint32) uint32 {
	if limit == 0 {
		return DefaultPageLimit
	}
	return limit
}

func decodeRequiredObjectParams(params json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{' {
		return rpc.NewError(contract.ErrCodeInvalidParams, "params must be a json object")
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return rpc.NewErrorf(contract.ErrCodeInvalidParams, "invalid params: %v", err)
	}
	return nil
}

func decodeOptionalObjectParams(params json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] != '{' {
		return rpc.NewError(contract.ErrCodeInvalidParams, "params must be a json object")
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return rpc.NewErrorf(contract.ErrCodeInvalidParams, "invalid params: %v", err)
	}
	return nil
}

func validateEmptyOrObjectParams(params json.RawMessage) error {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] != '{' {
		return rpc.NewError(contract.ErrCodeInvalidParams, "params must be a json object")
	}
	return nil
}
