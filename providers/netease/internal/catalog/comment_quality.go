package catalog

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

type upstreamComment struct {
	CommentID flexID `json:"commentId"`
	Content   string `json:"content"`
	Time      int64  `json:"time"`
	Liked     int64  `json:"likedCount"`
	IsLiked   bool   `json:"liked"`
	User      struct {
		UserID    int64  `json:"userId"`
		Nickname  string `json:"nickname"`
		AvatarURL string `json:"avatarUrl"`
		VipRights *struct {
			Associator *struct {
				IconURL string `json:"iconUrl"`
			} `json:"associator"`
			Redplus *struct {
				IconURL string `json:"iconUrl"`
			} `json:"redplus"`
		} `json:"vipRights"`
	} `json:"user"`
	IPLocation *struct {
		Location string `json:"location"`
	} `json:"ipLocation"`
	BeReplied []struct {
		Content string `json:"content"`
		User    struct {
			UserID   int64  `json:"userId"`
			Nickname string `json:"nickname"`
		} `json:"user"`
	} `json:"beReplied"`
	ShowFloorComment *struct {
		ReplyCount int64 `json:"replyCount"`
	} `json:"showFloorComment"`
}

func mapUpstreamComment(raw upstreamComment) (contract.CommentItem, bool) {
	id := raw.CommentID.clean()
	if id == "" {
		return contract.CommentItem{}, false
	}
	var replyCount int64
	if raw.ShowFloorComment != nil {
		replyCount = raw.ShowFloorComment.ReplyCount
	}
	var ipLoc *string
	if raw.IPLocation != nil {
		ipLoc = nonEmptyPtr(raw.IPLocation.Location)
	}
	var vipIcon *string
	if raw.User.VipRights != nil {
		if raw.User.VipRights.Redplus != nil {
			vipIcon = nonEmptyPtr(raw.User.VipRights.Redplus.IconURL)
		}
		if vipIcon == nil && raw.User.VipRights.Associator != nil {
			vipIcon = nonEmptyPtr(raw.User.VipRights.Associator.IconURL)
		}
	}
	var beReplied *contract.CommentReplyRef
	if len(raw.BeReplied) > 0 {
		first := raw.BeReplied[0]
		if strings.TrimSpace(first.Content) != "" || strings.TrimSpace(first.User.Nickname) != "" {
			beReplied = &contract.CommentReplyRef{
				UserID:   first.User.UserID,
				Nickname: strings.TrimSpace(first.User.Nickname),
				Content:  strings.TrimSpace(first.Content),
			}
		}
	}
	return contract.CommentItem{
		CommentID:  id,
		UserID:     raw.User.UserID,
		Nickname:   strings.TrimSpace(raw.User.Nickname),
		AvatarURL:  nonEmptyPtr(raw.User.AvatarURL),
		Content:    strings.TrimSpace(raw.Content),
		TimeMs:     raw.Time,
		LikedCount: clampUint32(raw.Liked),
		Liked:      raw.IsLiked,
		ReplyCount: clampUint32(replyCount),
		IPLocation: ipLoc,
		VipIconURL: vipIcon,
		BeReplied:  beReplied,
	}, true
}

func buildCommentThreadID(resourceType, resourceID string) (string, error) {
	kind, err := contract.ValidateCommentResourceType(resourceType)
	if err != nil {
		return "", rpc.NewError(contract.ErrCodeInvalidParams, err.Error())
	}
	id := strings.TrimSpace(resourceID)
	if id == "" {
		return "", rpc.NewError(contract.ErrCodeInvalidParams, "resource_id must not be empty")
	}
	switch kind {
	case contract.CommentResourceTrack:
		return "R_SO_4_" + id, nil
	case contract.CommentResourcePlaylist:
		return "A_PL_0_" + id, nil
	case contract.CommentResourceAlbum:
		return "R_AL_3_" + id, nil
	case contract.CommentResourcePodcast:
		return "A_DJ_1_" + id, nil
	default:
		return "", rpc.NewError(contract.ErrCodeInvalidParams, "unsupported resource type")
	}
}

func (s *Service) handleCommentList(ctx context.Context, params json.RawMessage) (any, error) {
	var req CommentListParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.CommentList(ctx, req)
}

type CommentAddParams struct {
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	Content      string `json:"content"`
}

func (s *Service) handleCommentAdd(ctx context.Context, params json.RawMessage) (any, error) {
	var req CommentAddParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	threadID, err := buildCommentThreadID(req.ResourceType, req.ResourceID)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(req.Content)
	if text == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "comment content must not be empty")
	}
	body, err := s.upstream.commentAdd(ctx, threadID, text)
	if err != nil {
		return nil, err
	}
	var env struct {
		Comment upstreamComment `json:"comment"`
	}
	if err := gateway.DecodeJSON(body, &env); err == nil {
		if mapped, ok := mapUpstreamComment(env.Comment); ok {
			return mapped, nil
		}
	}
	return map[string]any{"ok": true}, nil
}

func (u *defaultNeteaseUpstream) commentAdd(
	ctx context.Context,
	threadID string,
	content string,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, "/weapi/resource/comments/add", map[string]string{
		"threadId": threadID,
		"content":  content,
	}, nil)
}

func (u *httpUpstream) commentAdd(
	ctx context.Context,
	threadID string,
	content string,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, "/weapi/resource/comments/add", map[string]string{
		"threadId": threadID,
		"content":  content,
	})
}

type CommentLikeParams struct {
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	CommentID    string `json:"comment_id"`
	Liked        bool   `json:"liked"`
}

func (s *Service) handleCommentLike(ctx context.Context, params json.RawMessage) (any, error) {
	var req CommentLikeParams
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
	if _, err := s.upstream.commentLike(ctx, threadID, cid, req.Liked); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "liked": req.Liked}, nil
}

func commentLikePath(liked bool) string {
	if liked {
		return "/weapi/v1/comment/like"
	}
	return "/weapi/v1/comment/unlike"
}

func (u *defaultNeteaseUpstream) commentLike(
	ctx context.Context,
	threadID string,
	commentID string,
	liked bool,
) ([]byte, error) {
	return u.postWeapi(ctx, defaultMainOrigin, commentLikePath(liked), map[string]string{
		"threadId":  threadID,
		"commentId": commentID,
	}, nil)
}

func (u *httpUpstream) commentLike(
	ctx context.Context,
	threadID string,
	commentID string,
	liked bool,
) ([]byte, error) {
	return u.postForm(ctx, defaultMainOrigin, commentLikePath(liked), map[string]string{
		"threadId":  threadID,
		"commentId": commentID,
	})
}

func (s *Service) CommentList(
	ctx context.Context,
	req CommentListParams,
) (contract.CommentPage, error) {
	threadID, err := buildCommentThreadID(req.ResourceType, req.ResourceID)
	if err != nil {
		return contract.CommentPage{}, err
	}
	sortOrder, err := contract.ValidateCommentSortOrder(req.Sort)
	if err != nil {
		return contract.CommentPage{}, rpc.NewError(contract.ErrCodeInvalidParams, err.Error())
	}
	pageNo := req.PageNo
	if pageNo == 0 {
		pageNo = 1
	}
	pageSize := req.PageSize
	if pageSize == 0 {
		pageSize = 20
	}
	sortType := "2"
	cursor := ""
	if req.Cursor != nil {
		cursor = strings.TrimSpace(*req.Cursor)
	}
	switch sortOrder {
	case contract.CommentSortHot:
		sortType = "2"
		if cursor == "" {
			cursor = "normalHot#" + formatUint32((pageNo-1)*pageSize)
		}
	case contract.CommentSortLatest:
		sortType = "3"
		if cursor == "" {
			cursor = "0"
		}
	case contract.CommentSortRecommend:
		sortType = "99"
		if cursor == "" {
			cursor = formatUint32((pageNo - 1) * pageSize)
		}
	}
	body, err := s.upstream.commentList(ctx, threadID, sortType, pageNo, pageSize, cursor)
	if err != nil {
		return contract.CommentPage{}, err
	}
	var env struct {
		Data struct {
			Comments   []upstreamComment `json:"comments"`
			TotalCount int64             `json:"totalCount"`
			HasMore    bool              `json:"hasMore"`
			Cursor     string            `json:"cursor"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.CommentPage{}, err
	}
	items := make([]contract.CommentItem, 0, len(env.Data.Comments))
	for _, raw := range env.Data.Comments {
		if mapped, ok := mapUpstreamComment(raw); ok {
			items = append(items, mapped)
		}
	}
	return contract.CommentPage{
		Comments: items,
		Total:    clampUint32(env.Data.TotalCount),
		HasMore:  env.Data.HasMore,
		Cursor:   nonEmptyPtr(env.Data.Cursor),
	}, nil
}

func (s *Service) handleCommentFloor(ctx context.Context, params json.RawMessage) (any, error) {
	var req CommentFloorParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.CommentFloor(ctx, req)
}

func (s *Service) CommentFloor(
	ctx context.Context,
	req CommentFloorParams,
) (contract.CommentFloorPage, error) {
	threadID, err := buildCommentThreadID(req.ResourceType, req.ResourceID)
	if err != nil {
		return contract.CommentFloorPage{}, err
	}
	parentID := strings.TrimSpace(req.ParentCommentID)
	if parentID == "" {
		return contract.CommentFloorPage{}, rpc.NewError(
			contract.ErrCodeInvalidParams,
			"parent_comment_id must not be empty",
		)
	}
	limit := req.Limit
	if limit == 0 {
		limit = 20
	}
	body, err := s.upstream.commentFloor(ctx, parentID, threadID, limit, req.TimeMs)
	if err != nil {
		return contract.CommentFloorPage{}, err
	}
	var env struct {
		Data struct {
			OwnerComment *upstreamComment  `json:"ownerComment"`
			Comments     []upstreamComment `json:"comments"`
			TotalCount   int64             `json:"totalCount"`
			HasMore      bool              `json:"hasMore"`
			Time         int64             `json:"time"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return contract.CommentFloorPage{}, err
	}
	var owner *contract.CommentItem
	if env.Data.OwnerComment != nil {
		if mapped, ok := mapUpstreamComment(*env.Data.OwnerComment); ok {
			owner = &mapped
		}
	}
	items := make([]contract.CommentItem, 0, len(env.Data.Comments))
	for _, raw := range env.Data.Comments {
		if mapped, ok := mapUpstreamComment(raw); ok {
			items = append(items, mapped)
		}
	}
	var nextTime *int64
	if env.Data.Time > 0 {
		ts := env.Data.Time
		nextTime = &ts
	}
	return contract.CommentFloorPage{
		OwnerComment: owner,
		Comments:     items,
		Total:        clampUint32(env.Data.TotalCount),
		HasMore:      env.Data.HasMore,
		NextTimeMs:   nextTime,
	}, nil
}

type TrackQualitiesParams struct {
	ID string `json:"id"`
}

type upstreamQualitySpec struct {
	Br   int64   `json:"br"`
	Size int64   `json:"size"`
	Sr   int64   `json:"sr"`
	Vd   float64 `json:"vd"`
}

func detectAiRemaster(
	tier string,
	spec *upstreamQualitySpec,
	nativeMaxSR int64,
	hasLegacyNativeVd bool,
) bool {
	switch tier {
	case "jyeffect", "sky", "vivid", "dolby":
		return true
	case "jymaster":
		if hasLegacyNativeVd && spec.Vd != 0 && math.Abs(spec.Vd) < 200 {
			return true
		}
		if nativeMaxSR > 0 && spec.Sr > nativeMaxSR {
			return true
		}
		return false
	default:
		return false
	}
}

func (s *Service) handleTrackQualities(
	ctx context.Context,
	params json.RawMessage,
) (any, error) {
	var req TrackQualitiesParams
	if err := decodeRequiredObjectParams(params, &req); err != nil {
		return nil, err
	}
	return s.TrackQualities(ctx, req)
}

func (s *Service) TrackQualities(
	ctx context.Context,
	req TrackQualitiesParams,
) ([]contract.TrackQualityOption, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "track id must not be empty")
	}
	body, err := s.upstream.songMusicDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data struct {
			L  *upstreamQualitySpec `json:"l"`
			M  *upstreamQualitySpec `json:"m"`
			H  *upstreamQualitySpec `json:"h"`
			Sq *upstreamQualitySpec `json:"sq"`
			Hr *upstreamQualitySpec `json:"hr"`
			Je *upstreamQualitySpec `json:"je"`
			Sk *upstreamQualitySpec `json:"sk"`
			Vi *upstreamQualitySpec `json:"vi"`
			Db *upstreamQualitySpec `json:"db"`
			Jm *upstreamQualitySpec `json:"jm"`
		} `json:"data"`
	}
	if err := gateway.DecodeJSON(body, &env); err != nil {
		return nil, err
	}
	candidates := []struct {
		tier string
		spec *upstreamQualitySpec
	}{
		{"standard", env.Data.L},
		{"higher", env.Data.M},
		{"exhigh", env.Data.H},
		{"lossless", env.Data.Sq},
		{"hires", env.Data.Hr},
		{"jyeffect", env.Data.Je},
		{"sky", env.Data.Sk},
		{"vivid", env.Data.Vi},
		{"dolby", env.Data.Db},
		{"jymaster", env.Data.Jm},
	}
	nativeMaxSR := int64(0)
	hasLegacyNativeVd := false
	for _, nativeSpec := range []*upstreamQualitySpec{
		env.Data.Hr,
		env.Data.Sq,
		env.Data.H,
		env.Data.M,
		env.Data.L,
	} {
		if nativeSpec == nil {
			continue
		}
		if nativeSpec.Sr > nativeMaxSR {
			nativeMaxSR = nativeSpec.Sr
		}
		if math.Abs(nativeSpec.Vd) >= 1000 {
			hasLegacyNativeVd = true
		}
	}

	out := make([]contract.TrackQualityOption, 0, len(candidates))
	for _, c := range candidates {
		if c.spec == nil {
			continue
		}
		var srPtr *uint32
		if c.spec.Sr > 0 {
			sr := clampUint32(c.spec.Sr)
			srPtr = &sr
		}
		var brPtr *uint32
		if c.spec.Br > 0 {
			br := clampUint32(c.spec.Br)
			brPtr = &br
		}
		out = append(out, contract.TrackQualityOption{
			Tier:         c.tier,
			SampleRateHz: srPtr,
			BitrateBps:   brPtr,
			SizeBytes:    positiveUint64Ptr(c.spec.Size),
			IsAiRemaster: detectAiRemaster(c.tier, c.spec, nativeMaxSR, hasLegacyNativeVd),
		})
	}
	return out, nil
}
