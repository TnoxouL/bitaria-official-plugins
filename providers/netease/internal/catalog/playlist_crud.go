package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

type PlaylistCreateParams struct {
	Name    string `json:"name"`
	Privacy bool   `json:"privacy"`
}

type PlaylistUpdateParams struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

type PlaylistDeleteParams struct {
	ID string `json:"id"`
}

type PlaylistTracksModifyParams struct {
	PlaylistID string   `json:"playlist_id"`
	TrackIDs   []string `json:"track_ids"`
	Add        bool     `json:"add"`
}

func (s *Service) handlePlaylistCreate(ctx context.Context, params json.RawMessage) (any, error) {
	var req PlaylistCreateParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PlaylistCreate(ctx, req)
}

func (s *Service) PlaylistCreate(
	ctx context.Context,
	req PlaylistCreateParams,
) (contract.PlaylistSummary, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return contract.PlaylistSummary{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"playlist name must not be empty",
		)
	}
	privacy := "0"
	if req.Privacy {
		privacy = "10"
	}
	body, err := s.upstream.createPlaylist(ctx, name, privacy)
	if err != nil {
		return contract.PlaylistSummary{}, err
	}
	var env struct {
		ID       flexID            `json:"id"`
		Playlist *upstreamPlaylist `json:"playlist"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.PlaylistSummary{}, err
	}
	if env.Playlist != nil {
		if env.Playlist.ID.clean() == "" {
			env.Playlist.ID = env.ID
		}
		if mapped, ok := mapUpstreamPlaylist(*env.Playlist); ok {
			if mapped.Title == "" {
				mapped.Title = name
			}
			return mapped, nil
		}
	}
	rootID := env.ID.clean()
	if rootID == "" {
		return contract.PlaylistSummary{}, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response missing created playlist id",
		)
	}
	return contract.PlaylistSummary{
		ID:    rootID,
		Title: name,
	}, nil
}

func (s *Service) handlePlaylistUpdate(ctx context.Context, params json.RawMessage) (any, error) {
	var req PlaylistUpdateParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PlaylistUpdate(ctx, req)
}

func (s *Service) PlaylistUpdate(
	ctx context.Context,
	req PlaylistUpdateParams,
) (ActionResult, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"playlist id must not be empty",
		)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"playlist name must not be empty",
		)
	}
	body, err := s.upstream.updatePlaylist(ctx, id, name, req.Description)
	if err != nil {
		return ActionResult{}, err
	}
	var rawMap map[string]json.RawMessage
	if err := gateway.DecodeJSON(body, &rawMap); err != nil {
		return ActionResult{}, err
	}
	requiredPaths := []string{pathBatchPlaylistUpdateName}
	if req.Description != nil {
		requiredPaths = append(requiredPaths, pathBatchPlaylistUpdateDesc)
	}
	for _, subPath := range requiredPaths {
		if err := inspectBatchSubResponse(rawMap, subPath); err != nil {
			return ActionResult{}, err
		}
	}
	return ActionResult{Ok: true}, nil
}

func inspectBatchSubResponse(rawMap map[string]json.RawMessage, subPath string) error {
	subRaw, exists := rawMap[subPath]
	if !exists {
		return rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream batch response missing sub-response for %s",
			subPath,
		)
	}
	trimmed := bytes.TrimSpace(subRaw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream batch response has null sub-response for %s",
			subPath,
		)
	}
	subBody := trimmed
	if trimmed[0] == '"' {
		var nested string
		if err := json.Unmarshal(trimmed, &nested); err != nil {
			return rpc.NewErrorf(
				contract.ErrCodeUpstreamInvalidResponse,
				"invalid batch sub-response string for %s: %v",
				subPath,
				err,
			)
		}
		subBody = []byte(nested)
	}
	if err := gateway.InspectUpstreamResponse(200, subBody); err != nil {
		var rpcErr *rpc.RpcError
		if errors.As(err, &rpcErr) && rpcErr != nil {
			return rpc.NewErrorf(
				rpcErr.Code,
				"playlist update failed at %s: %s",
				subPath,
				rpcErr.Error(),
			)
		}
		return rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"playlist update failed at %s: %v",
			subPath,
			err,
		)
	}
	return nil
}

func (s *Service) handlePlaylistDelete(ctx context.Context, params json.RawMessage) (any, error) {
	var req PlaylistDeleteParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PlaylistDelete(ctx, req)
}

func (s *Service) PlaylistDelete(
	ctx context.Context,
	req PlaylistDeleteParams,
) (ActionResult, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"playlist id must not be empty",
		)
	}
	if _, err := s.upstream.deletePlaylist(ctx, id); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Ok: true}, nil
}

func (s *Service) handlePlaylistTracksModify(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req PlaylistTracksModifyParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PlaylistTracksModify(ctx, req)
}

func (s *Service) PlaylistTracksModify(
	ctx context.Context,
	req PlaylistTracksModifyParams,
) (ActionResult, error) {
	playlistID := strings.TrimSpace(req.PlaylistID)
	if playlistID == "" {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"playlist_id must not be empty",
		)
	}
	cleanedIDs := make([]string, 0, len(req.TrackIDs))
	for _, rawID := range req.TrackIDs {
		if trimmed := strings.TrimSpace(rawID); trimmed != "" {
			cleanedIDs = append(cleanedIDs, trimmed)
		}
	}
	if len(cleanedIDs) == 0 {
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"track_ids must not be empty",
		)
	}
	op := "del"
	if req.Add {
		op = "add"
	}
	body, err := s.upstream.manipulatePlaylistTracks(ctx, playlistID, cleanedIDs, op)
	if err != nil {
		return ActionResult{}, err
	}
	code, err := gateway.ExtractRootCode(body)
	if err != nil {
		return ActionResult{}, err
	}
	if code == 502 {
		msg := gateway.ExtractUpstreamMessage(body)
		if msg != "" {
			return ActionResult{}, rpc.NewErrorf(
				contract.ErrCodeUpstreamInvalidResponse,
				"track already exists in playlist (code=502): %s",
				msg,
			)
		}
		return ActionResult{}, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"track already exists in playlist (code=502)",
		)
	}
	if code != 200 {
		msg := gateway.ExtractUpstreamMessage(body)
		if msg != "" {
			return ActionResult{}, rpc.NewErrorf(
				contract.ErrCodeUpstreamInvalidResponse,
				"playlist tracks modify rejected (code=%d): %s",
				code,
				msg,
			)
		}
		return ActionResult{}, rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"playlist tracks modify rejected (code=%d)",
			code,
		)
	}
	return ActionResult{Ok: true}, nil
}
