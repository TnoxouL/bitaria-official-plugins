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

type flexibleLyricText string

func (f *flexibleLyricText) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	if trimmed[0] == '"' {
		var direct string
		if err := json.Unmarshal(trimmed, &direct); err != nil {
			return err
		}
		*f = flexibleLyricText(direct)
		return nil
	}
	if trimmed[0] == '{' {
		var nested struct {
			Lyric string `json:"lyric"`
		}
		if err := json.Unmarshal(trimmed, &nested); err != nil {
			return err
		}
		*f = flexibleLyricText(nested.Lyric)
		return nil
	}
	return nil
}

func (f flexibleLyricText) value() string {
	raw := string(f)
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return raw
}

type upstreamLyricResponse struct {
	NoLyric     bool               `json:"nolyric"`
	Uncollected bool               `json:"uncollected"`
	Lrc         *flexibleLyricText `json:"lrc"`
	TLyric      *flexibleLyricText `json:"tlyric"`
	RomaLrc     *flexibleLyricText `json:"romalrc"`
	Yrc         *flexibleLyricText `json:"yrc"`
	YTLrc       *flexibleLyricText `json:"ytlrc"`
	YRomaLrc    *flexibleLyricText `json:"yromalrc"`
}

func (r upstreamLyricResponse) lrcText() string {
	if r.Lrc == nil {
		return ""
	}
	return r.Lrc.value()
}

func (r upstreamLyricResponse) tlyricText() string {
	if r.TLyric == nil {
		return ""
	}
	return r.TLyric.value()
}

func (r upstreamLyricResponse) romalrcText() string {
	if r.RomaLrc == nil {
		return ""
	}
	return r.RomaLrc.value()
}

func (r upstreamLyricResponse) yrcText() string {
	if r.Yrc == nil {
		return ""
	}
	return r.Yrc.value()
}

func (r upstreamLyricResponse) ytlrcText() string {
	if r.YTLrc == nil {
		return ""
	}
	return r.YTLrc.value()
}

func (r upstreamLyricResponse) yromalrcText() string {
	if r.YRomaLrc == nil {
		return ""
	}
	return r.YRomaLrc.value()
}

func (r upstreamLyricResponse) needsStandardSupplement() bool {
	if r.NoLyric {
		return false
	}
	if r.lrcText() == "" {
		return true
	}
	if r.TLyric == nil || (r.ytlrcText() != "" && r.tlyricText() == "") {
		return true
	}
	if r.RomaLrc == nil || (r.yromalrcText() != "" && r.romalrcText() == "") {
		return true
	}
	return false
}

func (s *Service) handleLyricGet(ctx context.Context, params json.RawMessage) (any, error) {
	var req LyricGetParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.GetLyric(ctx, req)
}

func (s *Service) GetLyric(
	ctx context.Context,
	req LyricGetParams,
) (contract.LyricBundle, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return contract.LyricBundle{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"track id must not be empty",
		)
	}

	v1Body, err := s.upstream.lyricV1(ctx, id)
	if err != nil {
		return contract.LyricBundle{}, err
	}
	var primary upstreamLyricResponse
	if err := gateway.DecodeJSON(v1Body, &primary); err != nil {
		return contract.LyricBundle{}, err
	}

	lrc := primary.lrcText()
	tlyric := primary.tlyricText()
	romalrc := primary.romalrcText()
	yrc := primary.yrcText()
	ytlrc := primary.ytlrcText()
	yromalrc := primary.yromalrcText()

	if primary.needsStandardSupplement() {
		legacyBody, legacyErr := s.upstream.lyricLegacy(ctx, id)
		if legacyErr != nil {
			if isHardUpstreamError(legacyErr) {
				return contract.LyricBundle{}, legacyErr
			}
		} else {
			var legacy upstreamLyricResponse
			if err := gateway.DecodeJSON(legacyBody, &legacy); err == nil {
				if lrc == "" {
					lrc = legacy.lrcText()
				}
				if tlyric == "" {
					tlyric = legacy.tlyricText()
				}
				if romalrc == "" {
					romalrc = legacy.romalrcText()
				}
			}
		}
	}

	if req.IsCloud && lrc == "" && yrc == "" {
		cloudLrc, cloudErr := s.tryFetchCloudLyric(ctx, id)
		if cloudErr != nil {
			if isHardUpstreamError(cloudErr) {
				return contract.LyricBundle{}, cloudErr
			}
		} else {
			if lrc == "" {
				lrc = cloudLrc.lrcText()
			}
			if tlyric == "" {
				tlyric = cloudLrc.tlyricText()
			}
			if romalrc == "" {
				romalrc = cloudLrc.romalrcText()
			}
		}
	}

	romanized := romalrc
	if romanized == "" {
		romanized = yromalrc
	}

	return contract.LyricBundle{
		OriginalLrc:       lrc,
		TranslatedLrc:     lyricStringPtr(tlyric),
		RomanizedLrc:      lyricStringPtr(romanized),
		WordByWordYrc:     lyricStringPtr(yrc),
		WordTranslatedLrc: lyricStringPtr(ytlrc),
	}, nil
}

func (s *Service) tryFetchCloudLyric(
	ctx context.Context,
	songID string,
) (upstreamLyricResponse, error) {
	uid := "0"
	if resolvedUID, err := s.resolveCurrentUserID(ctx); err == nil && resolvedUID != "" {
		uid = resolvedUID
	} else if isRateLimitError(err) {
		return upstreamLyricResponse{}, err
	}
	body, err := s.upstream.cloudLyric(ctx, songID, uid)
	if err != nil {
		return upstreamLyricResponse{}, err
	}
	var parsed upstreamLyricResponse
	if err := gateway.DecodeJSON(body, &parsed); err != nil {
		return upstreamLyricResponse{}, err
	}
	return parsed, nil
}

func isHardUpstreamError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var rpcErr *rpc.RpcError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return rpcErr.Code == contract.ErrCodeRateLimited ||
			rpcErr.Code == contract.ErrCodeNeedLogin
	}
	return false
}

func isRateLimitError(err error) bool {
	var rpcErr *rpc.RpcError
	return errors.As(err, &rpcErr) && rpcErr != nil && rpcErr.Code == contract.ErrCodeRateLimited
}

func lyricStringPtr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}
