package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

const (
	JsonRpcVersion          = "2.0"
	ProviderProtocolVersion = uint32(1)
	NeteaseProviderID       = "netease"

	ErrCodeParseError              = -32700
	ErrCodeInvalidRequest          = -32600
	ErrCodeMethodNotFound          = -32601
	ErrCodeInvalidParams           = -32602
	ErrCodeInternalError           = -32603
	ErrCodeNeedLogin               = -32001
	ErrCodeRateLimited             = -32002
	ErrCodeUpstreamInvalidResponse = -32003
	ErrCodeUnsupportedQualityTier  = -32004
	ErrCodeStreamUnavailable       = -32005

	CapQrLogin                    = "qr_login"
	CapSearch                     = "search"
	CapUserPlaylists              = "user_playlists"
	CapDailyRecommend             = "daily_recommend"
	CapPersonalFm                 = "personal_fm"
	CapCloudDisk                  = "cloud_disk"
	CapPodcast                    = "podcast"
	CapWordByWordLyric            = "word_by_word_lyric"
	CapScrobble                   = "scrobble"
	CapOptionalUnblockReplacement = "optional_unblock_replacement"

	SearchCategoryTrack    = "track"
	SearchCategoryAlbum    = "album"
	SearchCategoryArtist   = "artist"
	SearchCategoryPlaylist = "playlist"
	SearchCategoryPodcast  = "podcast"

	CommentResourceTrack    = "track"
	CommentResourcePlaylist = "playlist"
	CommentResourceAlbum    = "album"
	CommentResourcePodcast  = "podcast"

	CommentSortHot       = "hot"
	CommentSortLatest    = "latest"
	CommentSortRecommend = "recommend"
)

type JsonRpcRequest struct {
	JsonRpc string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (r JsonRpcRequest) Validate() error {
	if r.JsonRpc != JsonRpcVersion {
		return errors.New("unsupported jsonrpc version")
	}
	if strings.TrimSpace(r.Method) == "" {
		return errors.New("empty jsonrpc method")
	}
	return nil
}

type JsonRpcErrorPayload struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type JsonRpcResponse struct {
	JsonRpc string
	ID      uint64
	Result  json.RawMessage
	HasRes  bool
	Error   *JsonRpcErrorPayload
}

func NewOkResponse(id uint64, payload any) (JsonRpcResponse, error) {
	var raw json.RawMessage
	if payload == nil {
		raw = json.RawMessage("null")
	} else {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return JsonRpcResponse{}, err
		}
		raw = encoded
	}
	return JsonRpcResponse{
		JsonRpc: JsonRpcVersion,
		ID:      id,
		Result:  raw,
		HasRes:  true,
	}, nil
}

func NewErrorResponse(id uint64, code int, message string) JsonRpcResponse {
	return JsonRpcResponse{
		JsonRpc: JsonRpcVersion,
		ID:      id,
		Error: &JsonRpcErrorPayload{
			Code:    code,
			Message: message,
		},
	}
}

func (r JsonRpcResponse) Validate() error {
	if r.JsonRpc != JsonRpcVersion {
		return errors.New("unsupported jsonrpc version")
	}
	if r.HasRes == (r.Error != nil) {
		return errors.New("response must carry either result or error")
	}
	return nil
}

func (r JsonRpcResponse) MarshalJSON() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if r.Error != nil {
		type errWire struct {
			JsonRpc string               `json:"jsonrpc"`
			ID      uint64               `json:"id"`
			Error   *JsonRpcErrorPayload `json:"error"`
		}
		return json.Marshal(errWire{JsonRpc: r.JsonRpc, ID: r.ID, Error: r.Error})
	}
	res := r.Result
	if len(bytes.TrimSpace(res)) == 0 {
		res = json.RawMessage("null")
	}
	type okWire struct {
		JsonRpc string          `json:"jsonrpc"`
		ID      uint64          `json:"id"`
		Result  json.RawMessage `json:"result"`
	}
	return json.Marshal(okWire{JsonRpc: r.JsonRpc, ID: r.ID, Result: res})
}

func (r *JsonRpcResponse) UnmarshalJSON(data []byte) error {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawMap); err != nil {
		return err
	}
	var ver string
	if v, ok := rawMap["jsonrpc"]; ok {
		if err := json.Unmarshal(v, &ver); err != nil {
			return err
		}
	}
	var id uint64
	if idRaw, ok := rawMap["id"]; ok {
		if err := json.Unmarshal(idRaw, &id); err != nil {
			return err
		}
	}
	resRaw, hasRes := rawMap["result"]
	errRaw, hasErr := rawMap["error"]
	var errPayload *JsonRpcErrorPayload
	if hasErr && !bytes.Equal(bytes.TrimSpace(errRaw), []byte("null")) {
		var parsed JsonRpcErrorPayload
		if err := json.Unmarshal(errRaw, &parsed); err != nil {
			return err
		}
		errPayload = &parsed
	} else {
		hasErr = false
	}
	out := JsonRpcResponse{
		JsonRpc: ver,
		ID:      id,
		Result:  resRaw,
		HasRes:  hasRes,
		Error:   errPayload,
	}
	if hasErr && hasRes {
		return errors.New("ambiguous jsonrpc response")
	}
	if err := out.Validate(); err != nil {
		return err
	}
	*r = out
	return nil
}

type ProviderHandshake struct {
	ProviderID      string   `json:"provider_id"`
	DisplayName     string   `json:"display_name"`
	ProtocolVersion uint32   `json:"protocol_version"`
	Capabilities    []string `json:"capabilities"`
}

type AuthSessionStatus struct {
	LoggedIn          bool    `json:"logged_in"`
	UserID            *int64  `json:"user_id"`
	Nickname          *string `json:"nickname"`
	AvatarURL         *string `json:"avatar_url"`
	VipType           *int32  `json:"vip_type"`
	VipIconURL        *string `json:"vip_icon_url,omitempty"`
	VipDynamicIconURL *string `json:"vip_dynamic_icon_url,omitempty"`
	VipLabel          *string `json:"vip_label,omitempty"`
}

type QrLoginTicket struct {
	UniKey string `json:"unikey"`
	QrURL  string `json:"qr_url"`
}

type QrPollState struct {
	Status         string  `json:"status"`
	Nickname       *string `json:"nickname,omitempty"`
	CookieSnapshot *string `json:"cookie_snapshot,omitempty"`
}

func NewAuthorizedQrPollState(cookieSnapshot string) QrPollState {
	return QrPollState{
		Status:         "authorized",
		CookieSnapshot: &cookieSnapshot,
	}
}

type TrackSummary struct {
	ID          string   `json:"id"`
	ProviderID  string   `json:"provider_id"`
	Title       string   `json:"title"`
	Artists     []string `json:"artists"`
	ArtistIDs   []string `json:"artist_ids"`
	Album       string   `json:"album"`
	AlbumID     *string  `json:"album_id"`
	CoverURL    *string  `json:"cover_url"`
	DurationMs  *uint64  `json:"duration_ms"`
	IsCloud     bool     `json:"is_cloud"`
	IsPodcast   bool     `json:"is_podcast"`
	RequiresVIP bool     `json:"requires_vip,omitempty"`
}

type PlaylistSummary struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	CoverURL    *string `json:"cover_url"`
	TrackCount  uint32  `json:"track_count"`
	CreatorName *string `json:"creator_name"`
	Description *string `json:"description"`
	CreatorID   *int64  `json:"creator_id"`
}

type PlaylistDetail struct {
	Summary PlaylistSummary `json:"summary"`
	Tracks  []TrackSummary  `json:"tracks"`
}

type SearchPage struct {
	Tracks    []TrackSummary    `json:"tracks"`
	Playlists []PlaylistSummary `json:"playlists"`
	Total     uint32            `json:"total"`
	HasMore   bool              `json:"has_more"`
}

type LyricBundle struct {
	OriginalLrc       string  `json:"original_lrc"`
	TranslatedLrc     *string `json:"translated_lrc"`
	RomanizedLrc      *string `json:"romanized_lrc"`
	WordByWordYrc     *string `json:"word_by_word_yrc"`
	WordTranslatedLrc *string `json:"word_translated_lrc"`
}

type HeaderPair struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SourceOriginTag struct {
	Kind    string  `json:"kind"`
	StartMs *uint64 `json:"start_ms,omitempty"`
	EndMs   *uint64 `json:"end_ms,omitempty"`
}

func NewOfficialOriginTag() SourceOriginTag {
	return SourceOriginTag{Kind: "official_original"}
}

func NewFreeTrialOriginTag(startMs, endMs uint64) SourceOriginTag {
	return SourceOriginTag{
		Kind:    "free_trial_preview",
		StartMs: &startMs,
		EndMs:   &endMs,
	}
}

func NewUnblockedOriginTag() SourceOriginTag {
	return SourceOriginTag{Kind: "unblocked_third_party_replacement"}
}

type ResolvedAudioStream struct {
	URL                string          `json:"url"`
	Headers            []HeaderPair    `json:"headers"`
	ContainerHint      *string         `json:"container_hint"`
	DeclaredBitrateBps *uint32         `json:"declared_bitrate_bps"`
	SizeBytes          *uint64         `json:"size_bytes"`
	ExpiresAtUnixMs    *uint64         `json:"expires_at_unix_ms"`
	OriginTag          SourceOriginTag `json:"origin_tag"`
}

type TrackQualityOption struct {
	Tier         string  `json:"tier"`
	SampleRateHz *uint32 `json:"sample_rate_hz"`
	BitrateBps   *uint32 `json:"bitrate_bps"`
	SizeBytes    *uint64 `json:"size_bytes"`
	IsAiRemaster bool    `json:"is_ai_remaster"`
}

type ListenTogetherUser struct {
	UserID    string  `json:"user_id"`
	Nickname  string  `json:"nickname"`
	AvatarURL *string `json:"avatar_url"`
	Role      *string `json:"role"`
}

type ListenTogetherRoomInfo struct {
	RoomID    string  `json:"room_id"`
	CreatorID *string `json:"creator_id"`
	RoomType  *string `json:"room_type"`
	Status    *string `json:"status"`
	Joinable  bool    `json:"joinable"`
	ShareURL  string  `json:"share_url"`
}

type ListenTogetherStatus struct {
	InRoom    bool                 `json:"in_room"`
	RoomID    *string              `json:"room_id"`
	CreatorID *string              `json:"creator_id"`
	Status    *string              `json:"status"`
	Users     []ListenTogetherUser `json:"users"`
}

type ListenTogetherSyncPlaylist struct {
	RoomID  string   `json:"room_id"`
	SongIDs []string `json:"song_ids"`
	Version *string  `json:"version"`
}

type AlbumSummary struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Artists       []string `json:"artists"`
	CoverURL      *string  `json:"cover_url"`
	PublishTimeMs *int64   `json:"publish_time_ms"`
	TrackCount    uint32   `json:"track_count"`
}

type AlbumDetail struct {
	Summary     AlbumSummary   `json:"summary"`
	Description *string        `json:"description"`
	Tracks      []TrackSummary `json:"tracks"`
}

type ArtistSummary struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	AvatarURL  *string `json:"avatar_url"`
	BriefDesc  *string `json:"brief_desc"`
	MusicCount uint32  `json:"music_count"`
	AlbumCount uint32  `json:"album_count"`
}

type ArtistDetail struct {
	Artist    ArtistSummary  `json:"artist"`
	HotTracks []TrackSummary `json:"hot_tracks"`
	Albums    []AlbumSummary `json:"albums"`
}

type CommentReplyRef struct {
	UserID   int64  `json:"user_id"`
	Nickname string `json:"nickname"`
	Content  string `json:"content"`
}

type CommentItem struct {
	CommentID  string           `json:"comment_id"`
	UserID     int64            `json:"user_id"`
	Nickname   string           `json:"nickname"`
	AvatarURL  *string          `json:"avatar_url"`
	Content    string           `json:"content"`
	TimeMs     int64            `json:"time_ms"`
	LikedCount uint32           `json:"liked_count"`
	Liked      bool             `json:"liked"`
	ReplyCount uint32           `json:"reply_count"`
	IPLocation *string          `json:"ip_location,omitempty"`
	VipIconURL *string          `json:"vip_icon_url,omitempty"`
	BeReplied  *CommentReplyRef `json:"be_replied,omitempty"`
}

type CommentPage struct {
	Comments []CommentItem `json:"comments"`
	Total    uint32        `json:"total"`
	HasMore  bool          `json:"has_more"`
	Cursor   *string       `json:"cursor"`
}

type CommentFloorPage struct {
	OwnerComment *CommentItem  `json:"owner_comment"`
	Comments     []CommentItem `json:"comments"`
	Total        uint32        `json:"total"`
	HasMore      bool          `json:"has_more"`
	NextTimeMs   *int64        `json:"next_time_ms"`
}

func ValidateQualityTier(level string) (string, error) {
	cleaned := strings.TrimSpace(level)
	switch cleaned {
	case "standard",
		"higher",
		"exhigh",
		"lossless",
		"hires",
		"jyeffect",
		"sky",
		"vivid",
		"dolby",
		"jymaster":
		return cleaned, nil
	default:
		return "", errors.New("unsupported audio quality tier: " + cleaned)
	}
}

func ValidateSearchCategory(category string) (string, error) {
	cleaned := strings.TrimSpace(category)
	switch cleaned {
	case SearchCategoryTrack,
		SearchCategoryAlbum,
		SearchCategoryArtist,
		SearchCategoryPlaylist,
		SearchCategoryPodcast:
		return cleaned, nil
	default:
		return "", errors.New("unsupported search category: " + cleaned)
	}
}

func ValidateCommentResourceType(kind string) (string, error) {
	cleaned := strings.TrimSpace(kind)
	switch cleaned {
	case CommentResourceTrack,
		CommentResourcePlaylist,
		CommentResourceAlbum,
		CommentResourcePodcast:
		return cleaned, nil
	default:
		return "", errors.New("unsupported comment resource type: " + cleaned)
	}
}

func ValidateCommentSortOrder(sort string) (string, error) {
	cleaned := strings.TrimSpace(sort)
	if cleaned == "" {
		return CommentSortHot, nil
	}
	switch cleaned {
	case CommentSortHot, CommentSortLatest, CommentSortRecommend:
		return cleaned, nil
	default:
		return "", errors.New("unsupported comment sort order: " + cleaned)
	}
}
