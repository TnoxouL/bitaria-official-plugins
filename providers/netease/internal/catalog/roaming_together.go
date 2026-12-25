package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

type PersonalFmModeParams struct {
	Mode    string  `json:"mode"`
	SubMode *string `json:"sub_mode"`
	Limit   uint32  `json:"limit"`
}

type FmTrashParams struct {
	ID string `json:"id"`
}

type ListenTogetherRoomCheckParams struct {
	RoomID string `json:"room_id"`
}

type ListenTogetherAcceptParams struct {
	RoomID    string `json:"room_id"`
	InviterID string `json:"inviter_id"`
}

type ListenTogetherHeartbeatParams struct {
	RoomID     string `json:"room_id"`
	SongID     string `json:"song_id"`
	PlayStatus string `json:"play_status"`
	ProgressMs uint64 `json:"progress_ms"`
}

type ListenTogetherPlayCommandParams struct {
	RoomID       string `json:"room_id"`
	CommandType  string `json:"command_type"`
	ProgressMs   uint64 `json:"progress_ms"`
	PlayStatus   string `json:"play_status"`
	FormerSongID string `json:"former_song_id"`
	TargetSongID string `json:"target_song_id"`
	ClientSeq    string `json:"client_seq"`
}

type ListenTogetherSyncListCommandParams struct {
	RoomID      string   `json:"room_id"`
	CommandType string   `json:"command_type"`
	UserID      string   `json:"user_id"`
	Version     string   `json:"version"`
	DisplayList []string `json:"display_list"`
	RandomList  []string `json:"random_list"`
}

type ListenTogetherEndParams struct {
	RoomID string `json:"room_id"`
}

func (u *defaultNeteaseUpstream) personalFmMode(
	ctx context.Context,
	mode string,
	subMode string,
	limit uint32,
) ([]byte, error) {
	params := map[string]string{
		"mode":  mode,
		"limit": formatUint32(limit),
	}
	if subMode != "" {
		params["subMode"] = subMode
		params["submode"] = subMode
	}
	return u.postEapi(ctx, defaultMainOrigin, pathRadioModeEapi, pathRadioModeKey, params)
}

func (u *defaultNeteaseUpstream) fmTrash(ctx context.Context, songID string) ([]byte, error) {
	endpoint := pathFmTrash + "?alg=RT&songId=" + url.QueryEscape(songID) + "&time=25"
	return u.postWeapi(ctx, defaultMainOrigin, endpoint, map[string]string{
		"songId": songID,
	}, nil)
}

func (u *defaultNeteaseUpstream) ltStatus(ctx context.Context) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, pathLtStatus, nil, nil)
}

func (u *defaultNeteaseUpstream) ltRoomCreate(ctx context.Context) ([]byte, error) {
	return u.postEapi(ctx, defaultMainOrigin, pathLtRoomCreate, pathLtRoomCreateKey, map[string]string{
		"refer": "songplay_more",
	})
}

func (u *defaultNeteaseUpstream) ltRoomCheck(ctx context.Context, roomID string) ([]byte, error) {
	return u.postEapi(ctx, defaultMainOrigin, pathLtRoomCheck, pathLtRoomCheckKey, map[string]string{
		"roomId": roomID,
	})
}

func (u *defaultNeteaseUpstream) ltAccept(
	ctx context.Context,
	roomID string,
	inviterID string,
) ([]byte, error) {
	return u.postEapi(ctx, defaultMainOrigin, pathLtAccept, pathLtAcceptKey, map[string]string{
		"refer":     "inbox_invite",
		"roomId":    roomID,
		"inviterId": inviterID,
	})
}

func (u *defaultNeteaseUpstream) ltHeartbeat(
	ctx context.Context,
	roomID string,
	songID string,
	playStatus string,
	progressMs uint64,
) ([]byte, error) {
	return u.postEapi(ctx, defaultMainOrigin, pathLtHeartbeat, pathLtHeartbeatKey, map[string]string{
		"roomId":     roomID,
		"songId":     songID,
		"playStatus": playStatus,
		"progress":   strconv.FormatUint(progressMs, 10),
	})
}

func (u *defaultNeteaseUpstream) ltPlayCommand(
	ctx context.Context,
	roomID string,
	commandType string,
	progressMs uint64,
	playStatus string,
	formerSongID string,
	targetSongID string,
	clientSeq string,
) ([]byte, error) {
	cmdInfo, _ := json.Marshal(map[string]string{
		"commandType":  commandType,
		"progress":     strconv.FormatUint(progressMs, 10),
		"playStatus":   playStatus,
		"formerSongId": formerSongID,
		"targetSongId": targetSongID,
		"clientSeq":    clientSeq,
	})
	return u.postEapi(ctx, defaultMainOrigin, pathLtPlayCommand, pathLtPlayCommandKey, map[string]string{
		"roomId":      roomID,
		"commandInfo": string(cmdInfo),
	})
}

func (u *defaultNeteaseUpstream) ltSyncListCommand(
	ctx context.Context,
	roomID string,
	commandType string,
	userID string,
	version string,
	displayList []string,
	randomList []string,
) ([]byte, error) {
	if displayList == nil {
		displayList = make([]string, 0)
	}
	if randomList == nil {
		randomList = make([]string, 0)
	}
	playlistParam, _ := json.Marshal(map[string]any{
		"commandType": commandType,
		"version": []map[string]string{{
			"userId":  userID,
			"version": version,
		}},
		"anchorSongId":   "",
		"anchorPosition": -1,
		"randomList":     randomList,
		"displayList":    displayList,
	})
	return u.postEapi(ctx, defaultMainOrigin, pathLtSyncListCmd, pathLtSyncListCmdKey, map[string]string{
		"roomId":        roomID,
		"playlistParam": string(playlistParam),
	})
}

func (u *defaultNeteaseUpstream) ltSyncPlaylistGet(
	ctx context.Context,
	roomID string,
) ([]byte, error) {
	return u.postEapi(
		ctx,
		defaultMainOrigin,
		pathLtSyncPlaylist,
		pathLtSyncPlaylistKey,
		map[string]string{"roomId": roomID},
	)
}

func (u *defaultNeteaseUpstream) ltEnd(ctx context.Context, roomID string) ([]byte, error) {
	return u.postEapi(ctx, defaultMainOrigin, pathLtEnd, pathLtEndKey, map[string]string{
		"roomId": roomID,
	})
}

func (u *httpUpstream) personalFmMode(
	ctx context.Context,
	mode string,
	subMode string,
	limit uint32,
) ([]byte, error) {
	form := map[string]string{
		"mode":  mode,
		"limit": formatUint32(limit),
	}
	if subMode != "" {
		form["subMode"] = subMode
	}
	return u.postForm(ctx, defaultMainOrigin, pathRadioModeEapi, form)
}

func (u *httpUpstream) fmTrash(ctx context.Context, songID string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathFmTrash, map[string]string{
		"songId": songID,
	})
}

func (u *httpUpstream) ltStatus(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtStatus, nil)
}

func (u *httpUpstream) ltRoomCreate(ctx context.Context) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtRoomCreate, map[string]string{
		"refer": "songplay_more",
	})
}

func (u *httpUpstream) ltRoomCheck(ctx context.Context, roomID string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtRoomCheck, map[string]string{
		"roomId": roomID,
	})
}

func (u *httpUpstream) ltAccept(
	ctx context.Context,
	roomID string,
	inviterID string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtAccept, map[string]string{
		"roomId":    roomID,
		"inviterId": inviterID,
	})
}

func (u *httpUpstream) ltHeartbeat(
	ctx context.Context,
	roomID string,
	songID string,
	playStatus string,
	progressMs uint64,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtHeartbeat, map[string]string{
		"roomId":     roomID,
		"songId":     songID,
		"playStatus": playStatus,
		"progress":   strconv.FormatUint(progressMs, 10),
	})
}

func (u *httpUpstream) ltPlayCommand(
	ctx context.Context,
	roomID string,
	commandType string,
	progressMs uint64,
	playStatus string,
	formerSongID string,
	targetSongID string,
	clientSeq string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtPlayCommand, map[string]string{
		"roomId":       roomID,
		"commandType":  commandType,
		"progress":     strconv.FormatUint(progressMs, 10),
		"playStatus":   playStatus,
		"formerSongId": formerSongID,
		"targetSongId": targetSongID,
		"clientSeq":    clientSeq,
	})
}

func (u *httpUpstream) ltSyncListCommand(
	ctx context.Context,
	roomID string,
	commandType string,
	userID string,
	version string,
	displayList []string,
	randomList []string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtSyncListCmd, map[string]string{
		"roomId":      roomID,
		"commandType": commandType,
		"userId":      userID,
		"version":     version,
		"displayList": strings.Join(displayList, ","),
		"randomList":  strings.Join(randomList, ","),
	})
}

func (u *httpUpstream) ltSyncPlaylistGet(ctx context.Context, roomID string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtSyncPlaylist, map[string]string{
		"roomId": roomID,
	})
}

func (u *httpUpstream) ltEnd(ctx context.Context, roomID string) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, pathLtEnd, map[string]string{
		"roomId": roomID,
	})
}

func (s *Service) handlePersonalFmMode(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req PersonalFmModeParams
	if err := decodeOptionalObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PersonalFmMode(ctx, req)
}

func (s *Service) PersonalFmMode(
	ctx context.Context,
	req PersonalFmModeParams,
) ([]contract.TrackSummary, error) {
	mode := strings.ToUpper(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "DEFAULT"
	}
	if mode == "AIDJ" {
		return s.PersonalRoaming(ctx)
	}
	subMode := ""
	if req.SubMode != nil {
		subMode = strings.ToUpper(strings.TrimSpace(*req.SubMode))
	}
	limit := req.Limit
	if limit == 0 {
		limit = 6
	}
	body, err := s.upstream.personalFmMode(ctx, mode, subMode, limit)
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

func (s *Service) handleFmTrash(ctx context.Context, params json.RawMessage) (any, error) {
	var req FmTrashParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.FmTrash(ctx, req)
}

func (s *Service) FmTrash(ctx context.Context, req FmTrashParams) (ActionResult, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"track id must not be empty",
		)
	}
	if _, err := s.upstream.fmTrash(ctx, id); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func buildListenTogetherShareURL(roomID string, creatorID *string) string {
	base := fmt.Sprintf("https://st.music.163.com/listen-together/share/?roomId=%s", url.QueryEscape(roomID))
	if creatorID != nil && strings.TrimSpace(*creatorID) != "" {
		base += "&inviterId=" + url.QueryEscape(strings.TrimSpace(*creatorID))
	}
	return base
}

type upstreamLtRoomInfo struct {
	RoomID    string           `json:"roomId"`
	CreatorID flexID           `json:"creatorId"`
	RoomType  string           `json:"roomType"`
	Status    string           `json:"status"`
	RoomUsers []upstreamLtUser `json:"roomUsers"`
}

type upstreamLtUser struct {
	UserID    flexID `json:"userId"`
	Nickname  string `json:"nickname"`
	AvatarURL string `json:"avatarUrl"`
	Role      string `json:"role"`
}

func mapListenTogetherUsers(raw []upstreamLtUser) []contract.ListenTogetherUser {
	out := make([]contract.ListenTogetherUser, 0, len(raw))
	for _, u := range raw {
		uid := u.UserID.clean()
		if uid == "" {
			continue
		}
		out = append(out, contract.ListenTogetherUser{
			UserID:    uid,
			Nickname:  strings.TrimSpace(u.Nickname),
			AvatarURL: nonEmptyPtr(u.AvatarURL),
			Role:      nonEmptyPtr(u.Role),
		})
	}
	return out
}

func (s *Service) handleListenTogetherStatus(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.ListenTogetherStatus(ctx)
}

func (s *Service) ListenTogetherStatus(
	ctx context.Context,
) (contract.ListenTogetherStatus, error) {
	body, err := s.upstream.ltStatus(ctx)
	if err != nil {
		return contract.ListenTogetherStatus{}, err
	}
	var env struct {
		Data struct {
			InRoom   bool                `json:"inRoom"`
			RoomInfo *upstreamLtRoomInfo `json:"roomInfo"`
			Status   string              `json:"status"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.ListenTogetherStatus{}, err
	}
	res := contract.ListenTogetherStatus{
		InRoom: env.Data.InRoom,
		Status: nonEmptyPtr(env.Data.Status),
		Users:  make([]contract.ListenTogetherUser, 0),
	}
	if env.Data.RoomInfo != nil {
		res.RoomID = nonEmptyPtr(env.Data.RoomInfo.RoomID)
		res.CreatorID = nonEmptyPtr(env.Data.RoomInfo.CreatorID.clean())
		if res.Status == nil {
			res.Status = nonEmptyPtr(env.Data.RoomInfo.Status)
		}
		res.Users = mapListenTogetherUsers(env.Data.RoomInfo.RoomUsers)
		if res.RoomID != nil {
			res.InRoom = true
		}
	}
	return res, nil
}

func (s *Service) handleListenTogetherRoomCreate(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	if err := validateEmptyOrObjectParams(params); err != nil {
		return nil, err
	}
	return s.ListenTogetherRoomCreate(ctx)
}

func (s *Service) ListenTogetherRoomCreate(
	ctx context.Context,
) (contract.ListenTogetherRoomInfo, error) {
	body, err := s.upstream.ltRoomCreate(ctx)
	if err != nil {
		return contract.ListenTogetherRoomInfo{}, err
	}
	var env struct {
		Data struct {
			RoomInfo upstreamLtRoomInfo `json:"roomInfo"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.ListenTogetherRoomInfo{}, err
	}
	roomID := strings.TrimSpace(env.Data.RoomInfo.RoomID)
	if roomID == "" {
		return contract.ListenTogetherRoomInfo{}, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"listen together room_id missing from upstream response",
		)
	}
	creatorID := nonEmptyPtr(env.Data.RoomInfo.CreatorID.clean())
	return contract.ListenTogetherRoomInfo{
		RoomID:    roomID,
		CreatorID: creatorID,
		RoomType:  nonEmptyPtr(env.Data.RoomInfo.RoomType),
		Status:    nonEmptyPtr(env.Data.RoomInfo.Status),
		Joinable:  true,
		ShareURL:  buildListenTogetherShareURL(roomID, creatorID),
	}, nil
}

func (s *Service) handleListenTogetherRoomCheck(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req ListenTogetherRoomCheckParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ListenTogetherRoomCheck(ctx, req)
}

func (s *Service) ListenTogetherRoomCheck(
	ctx context.Context,
	req ListenTogetherRoomCheckParams,
) (contract.ListenTogetherRoomInfo, error) {
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return contract.ListenTogetherRoomInfo{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"room_id must not be empty",
		)
	}
	body, err := s.upstream.ltRoomCheck(ctx, roomID)
	if err != nil {
		return contract.ListenTogetherRoomInfo{}, err
	}
	var env struct {
		Data struct {
			Joinable  bool   `json:"joinable"`
			Status    string `json:"status"`
			CreatorID flexID `json:"creatorId"`
			RoomType  string `json:"roomType"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.ListenTogetherRoomInfo{}, err
	}
	creatorID := nonEmptyPtr(env.Data.CreatorID.clean())
	return contract.ListenTogetherRoomInfo{
		RoomID:    roomID,
		CreatorID: creatorID,
		RoomType:  nonEmptyPtr(env.Data.RoomType),
		Status:    nonEmptyPtr(env.Data.Status),
		Joinable:  env.Data.Joinable,
		ShareURL:  buildListenTogetherShareURL(roomID, creatorID),
	}, nil
}

func (s *Service) handleListenTogetherAccept(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req ListenTogetherAcceptParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ListenTogetherAccept(ctx, req)
}

func (s *Service) ListenTogetherAccept(
	ctx context.Context,
	req ListenTogetherAcceptParams,
) (ActionResult, error) {
	roomID := strings.TrimSpace(req.RoomID)
	inviterID := strings.TrimSpace(req.InviterID)
	if roomID == "" || inviterID == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"room_id and inviter_id must not be empty",
		)
	}
	if _, err := s.upstream.ltAccept(ctx, roomID, inviterID); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func (s *Service) handleListenTogetherHeartbeat(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req ListenTogetherHeartbeatParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ListenTogetherHeartbeat(ctx, req)
}

func (s *Service) ListenTogetherHeartbeat(
	ctx context.Context,
	req ListenTogetherHeartbeatParams,
) (ActionResult, error) {
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"room_id must not be empty",
		)
	}
	playStatus := strings.ToUpper(strings.TrimSpace(req.PlayStatus))
	if playStatus == "" {
		playStatus = "PLAY"
	}
	if _, err := s.upstream.ltHeartbeat(
		ctx,
		roomID,
		strings.TrimSpace(req.SongID),
		playStatus,
		req.ProgressMs,
	); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func (s *Service) handleListenTogetherPlayCommand(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req ListenTogetherPlayCommandParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ListenTogetherPlayCommand(ctx, req)
}

func (s *Service) ListenTogetherPlayCommand(
	ctx context.Context,
	req ListenTogetherPlayCommandParams,
) (ActionResult, error) {
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"room_id must not be empty",
		)
	}
	cmdType := strings.ToUpper(strings.TrimSpace(req.CommandType))
	if cmdType == "" {
		cmdType = "PLAY"
	}
	playStatus := strings.ToUpper(strings.TrimSpace(req.PlayStatus))
	if playStatus == "" {
		playStatus = "PLAY"
	}
	if _, err := s.upstream.ltPlayCommand(
		ctx,
		roomID,
		cmdType,
		req.ProgressMs,
		playStatus,
		strings.TrimSpace(req.FormerSongID),
		strings.TrimSpace(req.TargetSongID),
		strings.TrimSpace(req.ClientSeq),
	); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func (s *Service) handleListenTogetherSyncListCommand(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req ListenTogetherSyncListCommandParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ListenTogetherSyncListCommand(ctx, req)
}

func (s *Service) ListenTogetherSyncListCommand(
	ctx context.Context,
	req ListenTogetherSyncListCommandParams,
) (ActionResult, error) {
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"room_id must not be empty",
		)
	}
	cmdType := strings.ToUpper(strings.TrimSpace(req.CommandType))
	if cmdType == "" {
		cmdType = "REPLACE"
	}
	userID := strings.TrimSpace(req.UserID)
	if userID == "" {
		if resolved, err := s.resolveCurrentUserID(ctx); err == nil {
			userID = resolved
		}
	}
	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = "1"
	}
	if _, err := s.upstream.ltSyncListCommand(
		ctx,
		roomID,
		cmdType,
		userID,
		version,
		req.DisplayList,
		req.RandomList,
	); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func (s *Service) handleListenTogetherSyncPlaylistGet(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req ListenTogetherRoomCheckParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ListenTogetherSyncPlaylistGet(ctx, req)
}

func (s *Service) ListenTogetherSyncPlaylistGet(
	ctx context.Context,
	req ListenTogetherRoomCheckParams,
) (contract.ListenTogetherSyncPlaylist, error) {
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return contract.ListenTogetherSyncPlaylist{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"room_id must not be empty",
		)
	}
	body, err := s.upstream.ltSyncPlaylistGet(ctx, roomID)
	if err != nil {
		return contract.ListenTogetherSyncPlaylist{}, err
	}
	var env struct {
		Data struct {
			Playlist struct {
				DisplayList struct {
					Result []flexID `json:"result"`
				} `json:"displayList"`
				Version flexID `json:"version"`
			} `json:"playlist"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.ListenTogetherSyncPlaylist{}, err
	}
	ids := make([]string, 0, len(env.Data.Playlist.DisplayList.Result))
	for _, raw := range env.Data.Playlist.DisplayList.Result {
		if id := raw.clean(); id != "" {
			ids = append(ids, id)
		}
	}
	return contract.ListenTogetherSyncPlaylist{
		RoomID:  roomID,
		SongIDs: ids,
		Version: nonEmptyPtr(env.Data.Playlist.Version.clean()),
	}, nil
}

func (s *Service) handleListenTogetherEnd(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req ListenTogetherEndParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.ListenTogetherEnd(ctx, req)
}

func (s *Service) ListenTogetherEnd(
	ctx context.Context,
	req ListenTogetherEndParams,
) (ActionResult, error) {
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"room_id must not be empty",
		)
	}
	if _, err := s.upstream.ltEnd(ctx, roomID); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}
