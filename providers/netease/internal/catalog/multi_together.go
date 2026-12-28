package catalog

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

const (
	pathMultiLtCreate      = "/eapi/listen/together/multi/room/create"
	keyMultiLtCreate       = "/api/listen/together/multi/room/create"
	pathMultiLtJoin        = "/eapi/listen/together/multi/match/ack"
	keyMultiLtJoin         = "/api/listen/together/multi/match/ack"
	pathMultiLtStatus      = "/eapi/listen/together/multi/match/status/get"
	keyMultiLtStatus       = "/api/listen/together/multi/match/status/get"
	pathMultiLtHeartbeat   = "/eapi/listen/together/multi/match/heartbeat"
	keyMultiLtHeartbeat    = "/api/listen/together/multi/match/heartbeat"
	pathMultiLtOperate     = "/eapi/listen/together/multi/match/song/operate"
	keyMultiLtOperate      = "/api/listen/together/multi/match/song/operate"
	pathMultiLtExit        = "/eapi/listen/together/multi/match/exit"
	keyMultiLtExit         = "/api/listen/together/multi/match/exit"
	pathMultiLtChatHistory = "/eapi/listen/together/multi/match/msg/history"
	keyMultiLtChatHistory  = "/api/listen/together/multi/match/msg/history"
	pathMultiLtChatSend    = "/eapi/middle/im/chatroom/send"
	keyMultiLtChatSend     = "/api/middle/im/chatroom/send"
)

type MultiLtSnapshot struct {
	InRoom        bool                          `json:"in_room"`
	RoomID        *string                       `json:"room_id"`
	CreatorID     *string                       `json:"creator_id"`
	ChatRoomID    *string                       `json:"chat_room_id"`
	OnlineCount   int                           `json:"online_count"`
	Users         []contract.ListenTogetherUser `json:"users"`
	SongID        *string                       `json:"song_id"`
	SongBizID     *string                       `json:"song_biz_id"`
	PlayedMs      int64                         `json:"played_ms"`
	DurationMs    int64                         `json:"duration_ms"`
	WaitSongCount int                           `json:"wait_song_count"`
	ShareURL      *string                       `json:"share_url"`
}

type MultiLtChatRecord struct {
	ID        string  `json:"id"`
	UserID    string  `json:"user_id"`
	Nickname  string  `json:"nickname"`
	AvatarURL *string `json:"avatar_url"`
	Text      string  `json:"text"`
	TimeMs    int64   `json:"time_ms"`
}

type MultiLtChatPage struct {
	Records []MultiLtChatRecord `json:"records"`
	More    bool                `json:"more"`
	Cursor  *string             `json:"cursor"`
}

type MultiLtCreateParams struct {
	SongID        string   `json:"song_id"`
	AllowStranger bool     `json:"allow_stranger"`
	InviteUIDs    []string `json:"invite_uids"`
}

type MultiLtJoinParams struct {
	RoomID     string `json:"room_id"`
	InviterUID string `json:"inviter_uid"`
}

type MultiLtRoomParams struct {
	RoomID string `json:"room_id"`
}

type MultiLtOperateParams struct {
	RoomID  string `json:"room_id"`
	SongID  string `json:"song_id"`
	BizID   string `json:"biz_id"`
	Operate int    `json:"operate"`
}

type MultiLtChatHistoryParams struct {
	RoomID string `json:"room_id"`
	Cursor string `json:"cursor"`
}

type MultiLtChatSendParams struct {
	RoomID string `json:"room_id"`
	Text   string `json:"text"`
}

type rawMultiLtSnap struct {
	RoomID             string `json:"roomId"`
	MultiLtRoomUserAgg struct {
		OnlineNums      int `json:"onlineNums"`
		OnlineUserInfos []struct {
			UID      flexID `json:"uid"`
			Nickname string `json:"nickname"`
			Avatar   string `json:"avatar"`
		} `json:"onlineUserInfos"`
	} `json:"multiLtRoomUserAgg"`
	MultiRoomInfoDTO struct {
		CreatorID  flexID `json:"creatorId"`
		ChatRoomID flexID `json:"chatRoomId"`
	} `json:"multiRoomInfoDTO"`
	RoomPlaySongInfo struct {
		PlaySong struct {
			SongID        flexID `json:"songId"`
			SongBizID     flexID `json:"songBizId"`
			SongDuration  int64  `json:"songDuration"`
			WaitSongCount int    `json:"waitSongCount"`
		} `json:"playSong"`
		PlayedTime    int64 `json:"playedTime"`
		StartTime     int64 `json:"startTime"`
		SongDuration  int64 `json:"songDuration"`
		WaitSongCount int   `json:"waitSongCount"`
	} `json:"roomPlaySongInfo"`
}

func mapMultiLtSnap(raw *rawMultiLtSnap) MultiLtSnapshot {
	if raw == nil || strings.TrimSpace(raw.RoomID) == "" {
		return MultiLtSnapshot{Users: make([]contract.ListenTogetherUser, 0)}
	}
	roomID := strings.TrimSpace(raw.RoomID)
	creatorID := nonEmptyPtr(raw.MultiRoomInfoDTO.CreatorID.clean())
	chatRoomID := nonEmptyPtr(raw.MultiRoomInfoDTO.ChatRoomID.clean())
	users := make([]contract.ListenTogetherUser, 0, len(raw.MultiLtRoomUserAgg.OnlineUserInfos))
	for _, u := range raw.MultiLtRoomUserAgg.OnlineUserInfos {
		uid := u.UID.clean()
		if uid == "" {
			continue
		}
		users = append(users, contract.ListenTogetherUser{
			UserID:    uid,
			Nickname:  strings.TrimSpace(u.Nickname),
			AvatarURL: nonEmptyPtr(u.Avatar),
		})
	}
	onlineCount := raw.MultiLtRoomUserAgg.OnlineNums
	if onlineCount <= 0 {
		onlineCount = len(users)
	}
	info := raw.RoomPlaySongInfo
	duration := info.SongDuration
	if duration <= 0 {
		duration = info.PlaySong.SongDuration
	}
	played := info.PlayedTime
	if info.StartTime > 0 {
		if delta := time.Now().UnixMilli() - info.StartTime; delta > 0 {
			played = delta
		}
	}
	if duration > 0 && played > duration {
		played = duration
	}
	waitCount := info.WaitSongCount
	if waitCount <= 0 {
		waitCount = info.PlaySong.WaitSongCount
	}
	shareURL := buildMultiLtShareURL(roomID, creatorID)
	return MultiLtSnapshot{
		InRoom:        true,
		RoomID:        &roomID,
		CreatorID:     creatorID,
		ChatRoomID:    chatRoomID,
		OnlineCount:   onlineCount,
		Users:         users,
		SongID:        nonEmptyPtr(info.PlaySong.SongID.clean()),
		SongBizID:     nonEmptyPtr(info.PlaySong.SongBizID.clean()),
		PlayedMs:      played,
		DurationMs:    duration,
		WaitSongCount: waitCount,
		ShareURL:      &shareURL,
	}
}

func buildMultiLtShareURL(roomID string, creatorID *string) string {
	base := "https://st.music.163.com/listen-together/multishare/index.html?roomId=" +
		url.QueryEscape(roomID) + "&isFLT=false"
	if creatorID != nil && strings.TrimSpace(*creatorID) != "" {
		base += "&inviterUid=" + url.QueryEscape(strings.TrimSpace(*creatorID))
	}
	return base
}

func (s *Service) handleMultiLtStatus(ctx context.Context, params json.RawMessage) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.MultiLtStatus(ctx)
}

func (s *Service) MultiLtStatus(ctx context.Context) (MultiLtSnapshot, error) {
	body, err := s.upstream.postRawEapi(ctx, pathMultiLtStatus, keyMultiLtStatus, map[string]string{})
	if err != nil {
		return MultiLtSnapshot{}, err
	}
	var env struct {
		Data struct {
			MultiLtRoomSnapshot *rawMultiLtSnap `json:"multiLtRoomSnapshot"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return MultiLtSnapshot{}, err
	}
	return mapMultiLtSnap(env.Data.MultiLtRoomSnapshot), nil
}

func (s *Service) handleMultiLtCreate(ctx context.Context, params json.RawMessage) (any, error) {
	var req MultiLtCreateParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	songID := strings.TrimSpace(req.SongID)
	if songID == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "song_id is required")
	}
	roomType := "1"
	if req.AllowStranger {
		roomType = "2"
	}
	inviteUids := "[]"
	if len(req.InviteUIDs) > 0 {
		cleaned := make([]string, 0, len(req.InviteUIDs))
		for _, uid := range req.InviteUIDs {
			uid = strings.TrimSpace(uid)
			if uid != "" {
				cleaned = append(cleaned, uid)
			}
		}
		if len(cleaned) > 0 {
			if b, err := json.Marshal(cleaned); err == nil {
				inviteUids = string(b)
			}
		}
	}
	body, err := s.upstream.postRawEapi(ctx, pathMultiLtCreate, keyMultiLtCreate, map[string]string{
		"type":       roomType,
		"songId":     songID,
		"groupIds":   "[]",
		"inviteUids": inviteUids,
	})
	if err != nil {
		return nil, err
	}
	var env struct {
		Data struct {
			Success             bool            `json:"success"`
			MultiLtRoomSnapshot *rawMultiLtSnap `json:"multiLtRoomSnapshot"`
			RoomID              string          `json:"roomId"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	if env.Data.MultiLtRoomSnapshot != nil {
		return mapMultiLtSnap(env.Data.MultiLtRoomSnapshot), nil
	}
	if strings.TrimSpace(env.Data.RoomID) != "" {
		rid := strings.TrimSpace(env.Data.RoomID)
		share := buildMultiLtShareURL(rid, nil)
		return MultiLtSnapshot{
			InRoom:      true,
			RoomID:      &rid,
			OnlineCount: 1,
			Users:       make([]contract.ListenTogetherUser, 0),
			ShareURL:    &share,
		}, nil
	}
	return s.MultiLtStatus(ctx)
}

func (s *Service) handleMultiLtJoin(ctx context.Context, params json.RawMessage) (any, error) {
	var req MultiLtJoinParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "room_id is required")
	}
	form := map[string]string{
		"roomId": roomID,
		"agree":  "true",
	}
	if uid := strings.TrimSpace(req.InviterUID); uid != "" {
		form["inviterUid"] = uid
	}
	if _, err := s.upstream.postRawEapi(ctx, pathMultiLtJoin, keyMultiLtJoin, form); err != nil {
		return nil, err
	}
	return s.MultiLtStatus(ctx)
}

func (s *Service) handleMultiLtHeartbeat(ctx context.Context, params json.RawMessage) (any, error) {
	var req MultiLtRoomParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "room_id is required")
	}
	_, err := s.upstream.postRawEapi(ctx, pathMultiLtHeartbeat, keyMultiLtHeartbeat, map[string]string{
		"roomId": roomID,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (s *Service) handleMultiLtOperate(ctx context.Context, params json.RawMessage) (any, error) {
	var req MultiLtOperateParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	roomID := strings.TrimSpace(req.RoomID)
	songID := strings.TrimSpace(req.SongID)
	if roomID == "" || songID == "" || req.Operate <= 0 {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "room_id, song_id and operate are required")
	}
	bizID := strings.TrimSpace(req.BizID)
	if bizID == "" {
		bizID = "0"
	}
	_, err := s.upstream.postRawEapi(ctx, pathMultiLtOperate, keyMultiLtOperate, map[string]string{
		"roomId":  roomID,
		"songId":  songID,
		"bizId":   bizID,
		"operate": strconv.Itoa(req.Operate),
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (s *Service) handleMultiLtExit(ctx context.Context, params json.RawMessage) (any, error) {
	var req MultiLtRoomParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "room_id is required")
	}
	_, err := s.upstream.postRawEapi(ctx, pathMultiLtExit, keyMultiLtExit, map[string]string{
		"roomId":   roomID,
		"exitType": "NORMAL_END",
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (s *Service) handleMultiLtChatHistory(ctx context.Context, params json.RawMessage) (any, error) {
	var req MultiLtChatHistoryParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "room_id is required")
	}
	form := map[string]string{"roomId": roomID}
	if c := strings.TrimSpace(req.Cursor); c != "" {
		form["cursor"] = c
	}
	body, err := s.upstream.postRawEapi(ctx, pathMultiLtChatHistory, keyMultiLtChatHistory, form)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data struct {
			Records []struct {
				ID         flexID `json:"id"`
				UID        flexID `json:"uid"`
				UserID     flexID `json:"userId"`
				Nickname   string `json:"nickname"`
				Avatar     string `json:"avatar"`
				AvatarURL  string `json:"avatarUrl"`
				Text       string `json:"text"`
				Msg        string `json:"msg"`
				Content    string `json:"content"`
				CreateTime int64  `json:"createTime"`
				Time       int64  `json:"time"`
			} `json:"records"`
			Page struct {
				More   bool   `json:"more"`
				Cursor string `json:"cursor"`
			} `json:"page"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	records := make([]MultiLtChatRecord, 0, len(env.Data.Records))
	for _, r := range env.Data.Records {
		uid := r.UID.clean()
		if uid == "" {
			uid = r.UserID.clean()
		}
		text := strings.TrimSpace(r.Text)
		if text == "" {
			text = strings.TrimSpace(r.Msg)
		}
		if text == "" {
			text = strings.TrimSpace(r.Content)
		}
		avatar := r.Avatar
		if avatar == "" {
			avatar = r.AvatarURL
		}
		ts := r.CreateTime
		if ts == 0 {
			ts = r.Time
		}
		records = append(records, MultiLtChatRecord{
			ID:        r.ID.clean(),
			UserID:    uid,
			Nickname:  strings.TrimSpace(r.Nickname),
			AvatarURL: nonEmptyPtr(avatar),
			Text:      text,
			TimeMs:    ts,
		})
	}
	return MultiLtChatPage{
		Records: records,
		More:    env.Data.Page.More,
		Cursor:  nonEmptyPtr(env.Data.Page.Cursor),
	}, nil
}

func (s *Service) handleMultiLtChatSend(ctx context.Context, params json.RawMessage) (any, error) {
	var req MultiLtChatSendParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	roomID := strings.TrimSpace(req.RoomID)
	text := strings.TrimSpace(req.Text)
	if roomID == "" || text == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "room_id and text are required")
	}
	snap, err := s.MultiLtStatus(ctx)
	if err != nil {
		return nil, err
	}
	chatRoomID := roomID
	if snap.ChatRoomID != nil && strings.TrimSpace(*snap.ChatRoomID) != "" {
		chatRoomID = strings.TrimSpace(*snap.ChatRoomID)
	}
	_, err = s.upstream.postRawEapi(ctx, pathMultiLtChatSend, keyMultiLtChatSend, map[string]string{
		"roomId":    chatRoomID,
		"bizRoomId": roomID,
		"msg":       text,
		"content":   text,
		"msgType":   "TEXT",
		"clientSeq": strconv.FormatInt(time.Now().UnixMilli(), 10),
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}
