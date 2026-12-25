package catalog_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bitaria/ncm-bridge/internal/catalog"
	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

func requireOSCookiePC(t *testing.T, r *http.Request) {
	t.Helper()
	c, err := r.Cookie("os")
	if err != nil || c.Value != "pc" {
		t.Errorf("expected os=pc cookie on %s, got %v %v", r.URL.Path, c, err)
	}
}

func setupCatalogRPC(t *testing.T, handler http.HandlerFunc) (*rpc.Server, *httptest.Server) {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	srv := rpc.NewServer()
	svc := catalog.NewService(gateway.NewSessionCookieJar(), catalog.WithBaseURL(ts.URL))
	svc.Register(srv)
	return srv, ts
}

func TestPlaylistSummaryMapsDescriptionAndCreatorID(t *testing.T) {
	srv, _ := setupCatalogRPC(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/weapi/user/playlist" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{
			"code": 200,
			"playlist": [
				{
					"id": 1001,
					"name": "My Jazz",
					"trackCount": 12,
					"description": "Late night vinyl",
					"creator": {"userId": 889900, "nickname": "HostUser"}
				},
				{
					"id": 1002,
					"name": "Empty Desc",
					"trackCount": 3,
					"description": "   ",
					"creator": {"userId": 0, "nickname": "Other"}
				}
			]
		}`))
	})

	var playlists []contract.PlaylistSummary
	mustResultJSON(t, srv, "catalog.user_playlists", map[string]any{"uid": "889900"}, &playlists)
	if len(playlists) != 2 {
		t.Fatalf("expected 2 playlists, got %d", len(playlists))
	}
	if playlists[0].Description == nil || *playlists[0].Description != "Late night vinyl" {
		t.Fatalf("unexpected description: %+v", playlists[0].Description)
	}
	if playlists[0].CreatorID == nil || *playlists[0].CreatorID != 889900 {
		t.Fatalf("unexpected creator_id: %+v", playlists[0].CreatorID)
	}
	if playlists[1].Description != nil || playlists[1].CreatorID != nil {
		t.Fatalf("expected nil description and creator_id, got %+v", playlists[1])
	}
}

func TestPlaylistCreateFullAndRootIDFallback(t *testing.T) {
	callCount := 0
	srv, _ := setupCatalogRPC(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/weapi/playlist/create" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		requireOSCookiePC(t, r)
		_ = r.ParseForm()
		callCount++
		if callCount == 1 {
			if r.FormValue("name") != "Private Mix" || r.FormValue("privacy") != "10" {
				t.Errorf("unexpected form on call 1: %v", r.Form)
			}
			_, _ = w.Write([]byte(`{
				"code": 200,
				"playlist": {
					"id": 7001,
					"name": "Private Mix",
					"trackCount": 0,
					"description": "Created desc",
					"creator": {"userId": 42, "nickname": "User42"}
				}
			}`))
			return
		}
		if r.FormValue("name") != "Public Root" || r.FormValue("privacy") != "0" {
			t.Errorf("unexpected form on call 2: %v", r.Form)
		}
		_, _ = w.Write([]byte(`{"code": 200, "id": 7002}`))
	})

	var created1 contract.PlaylistSummary
	mustResultJSON(t, srv, "playlist.create", map[string]any{
		"name":    "Private Mix",
		"privacy": true,
	}, &created1)
	if created1.ID != "7001" || created1.Title != "Private Mix" {
		t.Fatalf("unexpected created1: %+v", created1)
	}
	if created1.CreatorID == nil || *created1.CreatorID != 42 {
		t.Fatalf("unexpected created1 creator_id: %+v", created1.CreatorID)
	}
	if created1.Description == nil || *created1.Description != "Created desc" {
		t.Fatalf("unexpected created1 description: %+v", created1.Description)
	}

	var created2 contract.PlaylistSummary
	mustResultJSON(t, srv, "playlist.create", map[string]any{
		"name":    "Public Root",
		"privacy": false,
	}, &created2)
	if created2.ID != "7002" || created2.Title != "Public Root" {
		t.Fatalf("unexpected created2 fallback: %+v", created2)
	}
}

func TestPlaylistUpdateBatchAndSubResponseChecks(t *testing.T) {
	mode := "both_ok"
	srv, _ := setupCatalogRPC(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/weapi/batch" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		requireOSCookiePC(t, r)
		_ = r.ParseForm()
		nameRaw := r.FormValue("/api/playlist/update/name")
		descRaw, hasDesc := r.Form["/api/playlist/desc/update"]

		switch mode {
		case "both_ok":
			var nameBody struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal([]byte(nameRaw), &nameBody); err != nil {
				t.Fatalf("invalid name payload: %v", err)
			}
			if nameBody.ID != "901" || nameBody.Name != `Rock "Live"` {
				t.Fatalf("unexpected name payload: %+v", nameBody)
			}
			if !hasDesc || len(descRaw) == 0 {
				t.Fatalf("expected /api/playlist/desc/update in batch form")
			}
			var descBody struct {
				ID   string `json:"id"`
				Desc string `json:"desc"`
			}
			if err := json.Unmarshal([]byte(descRaw[0]), &descBody); err != nil {
				t.Fatalf("invalid desc payload: %v", err)
			}
			if descBody.ID != "901" || descBody.Desc != "Line1\nLine2" {
				t.Fatalf("unexpected desc payload: %+v", descBody)
			}
			_, _ = w.Write([]byte(`{
				"code": 200,
				"/api/playlist/update/name": {"code": 200},
				"/api/playlist/desc/update": {"code": 200}
			}`))
		case "nil_desc":
			if hasDesc {
				t.Fatalf("expected /api/playlist/desc/update omitted when description is nil, got %v", descRaw)
			}
			_, _ = w.Write([]byte(`{
				"code": 200,
				"/api/playlist/update/name": {"code": 200}
			}`))
		case "sub_fail":
			_, _ = w.Write([]byte(`{
				"code": 200,
				"/api/playlist/update/name": {"code": 200},
				"/api/playlist/desc/update": {"code": 400, "message": "description too long"}
			}`))
		case "sub_need_login":
			_, _ = w.Write([]byte(`{
				"code": 200,
				"/api/playlist/update/name": {"code": 301, "message": "need login"}
			}`))
		}
	})

	var okRes catalog.ActionResult
	mustResultJSON(t, srv, "playlist.update", map[string]any{
		"id":          "901",
		"name":        `Rock "Live"`,
		"description": "Line1\nLine2",
	}, &okRes)
	if !okRes.Ok {
		t.Fatalf("expected ok=true")
	}

	mode = "nil_desc"
	okRes = catalog.ActionResult{}
	mustResultJSON(t, srv, "playlist.update", map[string]any{
		"id":          "901",
		"name":        "Renamed",
		"description": nil,
	}, &okRes)
	if !okRes.Ok {
		t.Fatalf("expected ok=true when description is nil")
	}

	mode = "sub_fail"
	failResp := dispatchRPC(t, srv, "playlist.update", map[string]any{
		"id":          "901",
		"name":        "Renamed",
		"description": "too long",
	})
	if failResp.Error == nil || failResp.Error.Code != contract.ErrCodeUpstreamInvalidResponse {
		t.Fatalf("expected ErrCodeUpstreamInvalidResponse, got %+v", failResp)
	}
	if !strings.Contains(failResp.Error.Message, "/api/playlist/desc/update") ||
		!strings.Contains(failResp.Error.Message, "description too long") {
		t.Fatalf("expected descriptive sub-error message, got %q", failResp.Error.Message)
	}

	mode = "sub_need_login"
	loginResp := dispatchRPC(t, srv, "playlist.update", map[string]any{
		"id":          "901",
		"name":        "Renamed",
		"description": nil,
	})
	if loginResp.Error == nil || loginResp.Error.Code != contract.ErrCodeNeedLogin {
		t.Fatalf("expected ErrCodeNeedLogin preserved from sub-response, got %+v", loginResp)
	}
}

func TestPlaylistDeleteAndTracksModify(t *testing.T) {
	dupMode := false
	srv, _ := setupCatalogRPC(t, func(w http.ResponseWriter, r *http.Request) {
		requireOSCookiePC(t, r)
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/weapi/playlist/remove":
			if r.FormValue("ids") != "[808]" {
				t.Errorf("unexpected ids param: %q", r.FormValue("ids"))
			}
			_, _ = w.Write([]byte(`{"code": 200}`))
		case "/weapi/playlist/manipulate/tracks":
			if r.FormValue("pid") != "808" || r.FormValue("imme") != "true" {
				t.Errorf("unexpected manipulate form: %v", r.Form)
			}
			if dupMode {
				_, _ = w.Write([]byte(`{"code": 502, "message": "duplicate track in playlist"}`))
				return
			}
			var ids []string
			if err := json.Unmarshal([]byte(r.FormValue("trackIds")), &ids); err != nil {
				t.Fatalf("invalid trackIds json: %v", err)
			}
			if len(ids) != 2 || ids[0] != "11" || ids[1] != "22" {
				t.Fatalf("unexpected trackIds: %v", ids)
			}
			if r.FormValue("op") != "add" && r.FormValue("op") != "del" {
				t.Errorf("unexpected op: %q", r.FormValue("op"))
			}
			_, _ = w.Write([]byte(`{"code": 200}`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	})

	var delRes catalog.ActionResult
	mustResultJSON(t, srv, "playlist.delete", map[string]any{"id": "808"}, &delRes)
	if !delRes.Ok {
		t.Fatalf("expected delete ok=true")
	}

	var addRes catalog.ActionResult
	mustResultJSON(t, srv, "playlist.tracks_modify", map[string]any{
		"playlist_id": "808",
		"track_ids":   []string{"11", "22"},
		"add":         true,
	}, &addRes)
	if !addRes.Ok {
		t.Fatalf("expected add ok=true")
	}

	var rmRes catalog.ActionResult
	mustResultJSON(t, srv, "playlist.tracks_modify", map[string]any{
		"playlist_id": "808",
		"track_ids":   []string{"11", "22"},
		"add":         false,
	}, &rmRes)
	if !rmRes.Ok {
		t.Fatalf("expected del ok=true")
	}

	dupMode = true
	dupResp := dispatchRPC(t, srv, "playlist.tracks_modify", map[string]any{
		"playlist_id": "808",
		"track_ids":   []string{"11"},
		"add":         true,
	})
	if dupResp.Error == nil || dupResp.Error.Code != contract.ErrCodeUpstreamInvalidResponse {
		t.Fatalf("expected ErrCodeUpstreamInvalidResponse for 502, got %+v", dupResp)
	}
	if !strings.Contains(dupResp.Error.Message, "502") ||
		!strings.Contains(dupResp.Error.Message, "already exists") {
		t.Fatalf("expected readable 502 message, got %q", dupResp.Error.Message)
	}
}

func TestPlaylistCrudInvalidParams(t *testing.T) {
	srv, _ := setupCatalogRPC(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("upstream must not be called on invalid params (%s)", r.URL.Path)
	})

	cases := []struct {
		method string
		params any
	}{
		{"playlist.create", map[string]any{"name": "   ", "privacy": false}},
		{"playlist.update", map[string]any{"id": "", "name": "Valid", "description": nil}},
		{"playlist.update", map[string]any{"id": "123", "name": "  ", "description": nil}},
		{"playlist.delete", map[string]any{"id": "  "}},
		{"playlist.tracks_modify", map[string]any{"playlist_id": "", "track_ids": []string{"1"}, "add": true}},
		{"playlist.tracks_modify", map[string]any{"playlist_id": "1", "track_ids": []string{}, "add": true}},
		{"playlist.tracks_modify", map[string]any{"playlist_id": "1", "track_ids": []string{"  "}, "add": false}},
	}

	for _, tc := range cases {
		resp := dispatchRPC(t, srv, tc.method, tc.params)
		if resp.Error == nil || resp.Error.Code != contract.ErrCodeInvalidParams {
			t.Fatalf("%s(%+v) expected ErrCodeInvalidParams (-32602), got %+v", tc.method, tc.params, resp)
		}
	}
}
