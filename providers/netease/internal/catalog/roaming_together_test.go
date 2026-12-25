package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"bitaria/ncm-bridge/internal/gateway"
)

func TestPersonalFmModeAndTrashEndpoints(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(pathRadioModeEapi, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("mode") != "SCENE_RCMD" || r.FormValue("subMode") != "NIGHT_EMO" {
			t.Errorf("unexpected radio mode form: %v", r.Form)
		}
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":[{
				"id":3458373098,"name":"Ex Nihilo",
				"ar":[{"id":1,"name":"HOYO-MiX"}],"al":{"id":2,"name":"OST"},"dt":217058
			}]
		}`))
	})
	mux.HandleFunc(pathFmTrash, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("songId") != "3458373098" {
			t.Errorf("unexpected trash songId: %q", r.FormValue("songId"))
		}
		_, _ = w.Write([]byte(`{"code":200}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc := NewService(gateway.NewSessionCookieJar(), WithBaseURL(srv.URL))
	sub := "NIGHT_EMO"
	tracks, err := svc.PersonalFmMode(context.Background(), PersonalFmModeParams{
		Mode:    "SCENE_RCMD",
		SubMode: &sub,
		Limit:   5,
	})
	if err != nil || len(tracks) != 1 || tracks[0].ID != "3458373098" {
		t.Fatalf("PersonalFmMode unexpected: %+v %v", tracks, err)
	}
	res, err := svc.FmTrash(context.Background(), FmTrashParams{ID: "3458373098"})
	if err != nil || !res.Ok {
		t.Fatalf("FmTrash failed: %v", err)
	}
}

func TestListenTogetherLifecycleEndpoints(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(pathLtStatus, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{
				"inRoom":true,
				"roomInfo":{
					"roomId":"room-1",
					"creatorId":42,
					"status":"AVAILABLE",
					"roomUsers":[{"userId":42,"nickname":"Host","role":"HOST"}]
				}
			}
		}`))
	})
	mux.HandleFunc(pathLtRoomCreate, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{"roomInfo":{"roomId":"room-1","creatorId":42,"roomType":"PRIVATE","status":"AVAILABLE"}}
		}`))
	})
	mux.HandleFunc(pathLtRoomCheck, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{"joinable":true,"status":"AVAILABLE","creatorId":42,"roomType":"PRIVATE"}
		}`))
	})
	mux.HandleFunc(pathLtAccept, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200}`))
	})
	mux.HandleFunc(pathLtHeartbeat, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200}`))
	})
	mux.HandleFunc(pathLtPlayCommand, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200}`))
	})
	mux.HandleFunc(pathLtSyncListCmd, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200}`))
	})
	mux.HandleFunc(pathLtSyncPlaylist, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{"playlist":{"displayList":{"result":[186016,3458373098]},"version":3}}
		}`))
	})
	mux.HandleFunc(pathLtEnd, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc := NewService(gateway.NewSessionCookieJar(), WithBaseURL(srv.URL))
	ctx := context.Background()

	room, err := svc.ListenTogetherRoomCreate(ctx)
	if err != nil || room.RoomID != "room-1" || !room.Joinable {
		t.Fatalf("ListenTogetherRoomCreate failed: %+v %v", room, err)
	}
	checked, err := svc.ListenTogetherRoomCheck(ctx, ListenTogetherRoomCheckParams{RoomID: "room-1"})
	if err != nil || !checked.Joinable {
		t.Fatalf("ListenTogetherRoomCheck failed: %+v %v", checked, err)
	}
	if _, err := svc.ListenTogetherAccept(ctx, ListenTogetherAcceptParams{
		RoomID: "room-1", InviterID: "42",
	}); err != nil {
		t.Fatalf("ListenTogetherAccept failed: %v", err)
	}
	status, err := svc.ListenTogetherStatus(ctx)
	if err != nil || !status.InRoom || len(status.Users) != 1 {
		t.Fatalf("ListenTogetherStatus unexpected: %+v %v", status, err)
	}
	if _, err := svc.ListenTogetherHeartbeat(ctx, ListenTogetherHeartbeatParams{
		RoomID: "room-1", SongID: "186016", PlayStatus: "PLAY", ProgressMs: 12000,
	}); err != nil {
		t.Fatalf("ListenTogetherHeartbeat failed: %v", err)
	}
	if _, err := svc.ListenTogetherPlayCommand(ctx, ListenTogetherPlayCommandParams{
		RoomID: "room-1", CommandType: "PLAY", TargetSongID: "186016",
	}); err != nil {
		t.Fatalf("ListenTogetherPlayCommand failed: %v", err)
	}
	if _, err := svc.ListenTogetherSyncListCommand(ctx, ListenTogetherSyncListCommandParams{
		RoomID: "room-1", CommandType: "REPLACE", UserID: "42", DisplayList: []string{"186016"},
	}); err != nil {
		t.Fatalf("ListenTogetherSyncListCommand failed: %v", err)
	}
	pl, err := svc.ListenTogetherSyncPlaylistGet(ctx, ListenTogetherRoomCheckParams{RoomID: "room-1"})
	if err != nil || len(pl.SongIDs) != 2 {
		t.Fatalf("ListenTogetherSyncPlaylistGet unexpected: %+v %v", pl, err)
	}
	if _, err := svc.ListenTogetherEnd(ctx, ListenTogetherEndParams{RoomID: "room-1"}); err != nil {
		t.Fatalf("ListenTogetherEnd failed: %v", err)
	}
}
