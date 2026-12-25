package catalog

import (
	"context"
	"encoding/json"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

const PlaylistSongDetailBatchSize = 500

type upstreamTrackIDRef struct {
	ID flexID `json:"id"`
}

type upstreamPlaylistDetailPayload struct {
	Playlist *struct {
		upstreamPlaylist
		Tracks   []upstreamSong       `json:"tracks"`
		TrackIDs []upstreamTrackIDRef `json:"trackIds"`
	} `json:"playlist"`
}

type upstreamSongDetailPayload struct {
	Songs []upstreamSong `json:"songs"`
}

func (s *Service) handlePlaylistDetail(ctx context.Context, params json.RawMessage) (any, error) {
	var req PlaylistDetailParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.PlaylistDetail(ctx, req)
}

func (s *Service) PlaylistDetail(
	ctx context.Context,
	req PlaylistDetailParams,
) (contract.PlaylistDetail, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return contract.PlaylistDetail{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"playlist id must not be empty",
		)
	}
	body, err := s.upstream.playlistDetail(ctx, id)
	if err != nil {
		return contract.PlaylistDetail{}, err
	}
	var env upstreamPlaylistDetailPayload
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.PlaylistDetail{}, err
	}
	if env.Playlist == nil {
		return contract.PlaylistDetail{}, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response missing playlist object",
		)
	}
	summary, ok := mapUpstreamPlaylist(env.Playlist.upstreamPlaylist)
	if !ok {
		summary = contract.PlaylistSummary{
			ID:          id,
			Title:       strings.TrimSpace(env.Playlist.Name),
			CoverURL:    nonEmptyPtr(env.Playlist.CoverImgURL, env.Playlist.PicURL),
			TrackCount:  clampUint32(env.Playlist.TrackCount),
			CreatorName: nonEmptyPtr(env.Playlist.Creator.Nickname),
		}
	}

	firstTracks := mapUpstreamSongs(env.Playlist.Tracks)
	orderedIDs := make([]string, 0, len(env.Playlist.TrackIDs))
	for _, ref := range env.Playlist.TrackIDs {
		if tid := ref.ID.clean(); tid != "" {
			orderedIDs = append(orderedIDs, tid)
		}
	}
	if len(orderedIDs) == 0 {
		return contract.PlaylistDetail{
			Summary: summary,
			Tracks:  firstTracks,
		}, nil
	}
	if summary.TrackCount == 0 {
		summary.TrackCount = uint32(len(orderedIDs))
	}

	trackByID := make(map[string]contract.TrackSummary, len(orderedIDs))
	for _, t := range firstTracks {
		trackByID[t.ID] = t
	}

	missingIDs := make([]string, 0)
	seenMissing := make(map[string]bool)
	for _, tid := range orderedIDs {
		if _, exists := trackByID[tid]; !exists && !seenMissing[tid] {
			seenMissing[tid] = true
			missingIDs = append(missingIDs, tid)
		}
	}

	for start := 0; start < len(missingIDs); start += PlaylistSongDetailBatchSize {
		if ctx != nil && ctx.Err() != nil {
			return contract.PlaylistDetail{}, ctx.Err()
		}
		end := start + PlaylistSongDetailBatchSize
		if end > len(missingIDs) {
			end = len(missingIDs)
		}
		batch := missingIDs[start:end]
		batchBody, batchErr := s.upstream.songDetail(ctx, batch)
		if batchErr != nil {
			return contract.PlaylistDetail{}, batchErr
		}
		var detailEnv upstreamSongDetailPayload
		if err := gateway.DecodeJSON(batchBody, &detailEnv); err != nil {
			return contract.PlaylistDetail{}, err
		}
		for _, rawSong := range detailEnv.Songs {
			if mapped, mappedOK := mapUpstreamSong(rawSong); mappedOK {
				trackByID[mapped.ID] = mapped
			}
		}
	}

	assembled := make([]contract.TrackSummary, 0, len(orderedIDs))
	for _, tid := range orderedIDs {
		if track, exists := trackByID[tid]; exists {
			assembled = append(assembled, track)
		}
	}

	return contract.PlaylistDetail{
		Summary: summary,
		Tracks:  assembled,
	}, nil
}
