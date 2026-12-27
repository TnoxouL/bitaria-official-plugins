package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"bitaria/ncm-bridge/internal/gateway"
)

func TestTrackChorusAndExtras(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case pathTrackChorus:
			_, _ = w.Write([]byte(`{"code":200,"chorus":[{"id":123,"startTime":54000,"endTime":86000}]}`))
		case pathTrackRedCount:
			_, _ = w.Write([]byte(`{"code":200,"data":{"count":125400,"countDesc":"10w+"}}`))
		case pathCloudDelete:
			_, _ = w.Write([]byte(`{"code":200}`))
		case pathSearchHotDetail:
			_, _ = w.Write([]byte(`{"code":200,"data":[{"searchWord":"夜曲","score":99999,"content":"经典","iconType":1}]}`))
		case pathCommentReply:
			_, _ = w.Write([]byte(`{"code":200,"comment":{"commentId":88888}}`))
		case pathSearch:
			_, _ = w.Write([]byte(`{"code":200,"result":{"userprofileCount":1,"userprofiles":[` +
				`{"userId":9527,"nickname":"AkiraTester","avatarUrl":"https://p1.example/a.jpg",` +
				`"signature":"Hi-Res lover","gender":1,"followed":false,"playlistCount":5,"followeds":42}]}}`))
		case pathUserFollowBase + "9527":
			_, _ = w.Write([]byte(`{"code":200}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	svc := NewService(gateway.NewSessionCookieJar(), WithBaseURL(ts.URL))
	ctx := context.Background()

	chorusAny, err := svc.handleTrackChorus(ctx, json.RawMessage(`{"track_id":"123"}`))
	if err != nil {
		t.Fatalf("handleTrackChorus error: %v", err)
	}
	chorus := chorusAny.(TrackChorusResult)
	if len(chorus.Chorus) != 1 || chorus.Chorus[0].StartMs != 54000 || chorus.Chorus[0].EndMs != 86000 {
		t.Fatalf("unexpected chorus: %+v", chorus)
	}

	redAny, err := svc.handleTrackRedCount(ctx, json.RawMessage(`{"track_id":"123"}`))
	if err != nil {
		t.Fatalf("handleTrackRedCount error: %v", err)
	}
	red := redAny.(TrackRedCountResult)
	if red.Count != 125400 || red.CountDesc != "10w+" {
		t.Fatalf("unexpected red count: %+v", red)
	}

	delAny, err := svc.handleCloudDelete(ctx, json.RawMessage(`{"track_ids":["11","22"]}`))
	if err != nil {
		t.Fatalf("handleCloudDelete error: %v", err)
	}
	delMap := delAny.(map[string]any)
	if delMap["ok"] != true || delMap["deleted"] != 2 {
		t.Fatalf("unexpected cloud delete: %+v", delMap)
	}

	hotAny, err := svc.handleSearchHot(ctx, nil)
	if err != nil {
		t.Fatalf("handleSearchHot error: %v", err)
	}
	hotMap := hotAny.(map[string]any)
	items := hotMap["items"].([]SearchHotItem)
	if len(items) != 1 || items[0].Keyword != "夜曲" {
		t.Fatalf("unexpected search hot: %+v", items)
	}

	replyAny, err := svc.handleCommentReply(
		ctx,
		json.RawMessage(`{"resource_type":"track","resource_id":"123","comment_id":"99","content":"赞"}`),
	)
	if err != nil {
		t.Fatalf("handleCommentReply error: %v", err)
	}
	replyMap := replyAny.(map[string]any)
	if replyMap["ok"] != true || replyMap["comment_id"] != "88888" {
		t.Fatalf("unexpected comment reply: %+v", replyMap)
	}

	usersAny, err := svc.handleSearchUsers(ctx, json.RawMessage(`{"keyword":"Akira","limit":10}`))
	if err != nil {
		t.Fatalf("handleSearchUsers error: %v", err)
	}
	usersMap := usersAny.(map[string]any)
	users := usersMap["users"].([]SearchUserItem)
	if len(users) != 1 || users[0].UserID != "9527" || users[0].Nickname != "AkiraTester" {
		t.Fatalf("unexpected search users: %+v", users)
	}

	followAny, err := svc.handleUserFollow(ctx, json.RawMessage(`{"user_id":"9527","follow":true}`))
	if err != nil {
		t.Fatalf("handleUserFollow error: %v", err)
	}
	followMap := followAny.(map[string]any)
	if followMap["ok"] != true || followMap["followed"] != true {
		t.Fatalf("unexpected user follow: %+v", followMap)
	}
}
