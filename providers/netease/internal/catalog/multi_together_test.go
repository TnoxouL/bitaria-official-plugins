package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"bitaria/ncm-bridge/internal/gateway"
)

func TestMultiListenTogetherStatusAndOperations(t *testing.T) {
	var hitPaths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitPaths = append(hitPaths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case pathMultiLtStatus:
			_, _ = w.Write([]byte(`{
				"code": 200,
				"data": {
					"multiLtRoomSnapshot": {
						"roomId": "multi-room-99",
						"multiRoomInfoDTO": { "creatorId": 1001, "chatRoomId": "chat-77" },
						"multiLtRoomUserAgg": {
							"onlineNums": 5,
							"onlineUserInfos": [
								{ "uid": 1001, "nickname": "Host", "avatar": "https://img/a.jpg" },
								{ "uid": 1002, "nickname": "Guest", "avatar": "https://img/b.jpg" }
							]
						},
						"roomPlaySongInfo": {
							"playSong": { "songId": 186016, "songBizId": "biz-1", "songDuration": 240000 },
							"playedTime": 45000,
							"waitSongCount": 3
						}
					}
				}
			}`))
		case pathMultiLtCreate, pathMultiLtJoin, pathMultiLtHeartbeat, pathMultiLtOperate, pathMultiLtExit:
			_, _ = w.Write([]byte(`{"code":200,"data":{"success":true,"failedCode":0,"roomId":"multi-room-99"}}`))
		case pathMultiLtChatHistory:
			_, _ = w.Write([]byte(`{
				"code": 200,
				"data": {
					"records": [
						{ "id": "m1", "uid": 1001, "nickname": "Host", "text": "好听", "createTime": 1700000000000 }
					],
					"page": { "more": false, "cursor": "c1" }
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := NewService(gateway.NewSessionCookieJar(), WithBaseURL(srv.URL))
	ctx := context.Background()

	snap, err := svc.MultiLtStatus(ctx)
	if err != nil {
		t.Fatalf("MultiLtStatus failed: %v", err)
	}
	if !snap.InRoom || snap.OnlineCount != 5 || len(snap.Users) != 2 {
		t.Fatalf("unexpected multi snapshot: %+v", snap)
	}
	if snap.SongID == nil || *snap.SongID != "186016" || snap.WaitSongCount != 3 {
		t.Fatalf("unexpected song info: %+v", snap)
	}

	rawCreate, _ := json.Marshal(MultiLtCreateParams{SongID: "186016", AllowStranger: true})
	if _, err := svc.handleMultiLtCreate(ctx, rawCreate); err != nil {
		t.Fatalf("handleMultiLtCreate failed: %v", err)
	}

	rawOp, _ := json.Marshal(MultiLtOperateParams{RoomID: "multi-room-99", SongID: "186016", Operate: 1})
	if _, err := svc.handleMultiLtOperate(ctx, rawOp); err != nil {
		t.Fatalf("handleMultiLtOperate failed: %v", err)
	}

	rawChat, _ := json.Marshal(MultiLtChatHistoryParams{RoomID: "multi-room-99"})
	res, err := svc.handleMultiLtChatHistory(ctx, rawChat)
	if err != nil {
		t.Fatalf("handleMultiLtChatHistory failed: %v", err)
	}
	page := res.(MultiLtChatPage)
	if len(page.Records) != 1 || page.Records[0].Text != "好听" {
		t.Fatalf("unexpected chat records: %+v", page)
	}
}
