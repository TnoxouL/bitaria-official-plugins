package catalog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"bitaria/ncm-bridge/internal/catalog"
	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
)

func dispatchRPC(t *testing.T, srv *rpc.Server, method string, params any) contract.JsonRpcResponse {
	t.Helper()
	reqMap := map[string]any{
		"jsonrpc": "2.0",
		"id":      uint64(1),
		"method":  method,
		"params":  params,
	}
	rawReq, err := json.Marshal(reqMap)
	if err != nil {
		t.Fatalf("marshal rpc request: %v", err)
	}
	return srv.Dispatch(context.Background(), rawReq)
}

func mustResultJSON(
	t *testing.T,
	srv *rpc.Server,
	method string,
	params any,
	dst any,
) []byte {
	t.Helper()
	resp := dispatchRPC(t, srv, method, params)
	if resp.Error != nil {
		t.Fatalf(
			"rpc %s returned unexpected error (%d): %s",
			method,
			resp.Error.Code,
			resp.Error.Message,
		)
	}
	if bytes.Contains(resp.Result, []byte(`"artists":null`)) ||
		bytes.Contains(resp.Result, []byte(`"tracks":null`)) ||
		bytes.Contains(resp.Result, []byte(`"playlists":null`)) {
		t.Fatalf("rpc %s result leaked null slice: %s", method, string(resp.Result))
	}
	if dst != nil {
		if err := json.Unmarshal(resp.Result, dst); err != nil {
			t.Fatalf("unmarshal %s result: %v\nraw: %s", method, err, string(resp.Result))
		}
	}
	return resp.Result
}

func TestPlaylistDetailBatches1205TracksInExactOrder(t *testing.T) {
	const totalTracks = 1205
	const firstScreenCount = 20

	expectedIDs := make([]string, totalTracks)
	for i := 0; i < totalTracks; i++ {
		perm := ((i * 73) + 19) % totalTracks
		expectedIDs[i] = strconv.Itoa(500000 + perm)
	}

	var mu sync.Mutex
	var batchSizes []int

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v6/playlist/detail":
			if gotID := r.FormValue("id"); gotID != "9001" {
				t.Errorf("unexpected playlist id: %s", gotID)
			}
			firstTracks := make([]map[string]any, 0, firstScreenCount)
			for i := 0; i < firstScreenCount; i++ {
				tid, _ := strconv.Atoi(expectedIDs[i])
				artists := []map[string]any{{"name": fmt.Sprintf("Artist-%d", tid)}}
				if i == 0 {
					artists = nil
				}
				firstTracks = append(firstTracks, map[string]any{
					"id":   tid,
					"name": fmt.Sprintf("Title-%d", tid),
					"ar":   artists,
					"al": map[string]any{
						"name":   fmt.Sprintf("Album-%d", tid),
						"picUrl": fmt.Sprintf("https://img.example.test/%d.jpg", tid),
					},
					"dt":        180000 + i*1000,
					"privilege": map[string]any{"fee": 8},
				})
			}
			trackIDObjs := make([]map[string]any, 0, totalTracks)
			for _, idStr := range expectedIDs {
				tid, _ := strconv.Atoi(idStr)
				trackIDObjs = append(trackIDObjs, map[string]any{"id": tid})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"playlist": map[string]any{
					"id":          9001,
					"name":        "Symphonic Anthology",
					"coverImgUrl": "https://img.example.test/pl9001.jpg",
					"trackCount":  totalTracks,
					"creator":     map[string]any{"nickname": "Curator"},
					"tracks":      firstTracks,
					"trackIds":    trackIDObjs,
				},
			})
		case "/weapi/v3/song/detail":
			rawC := r.FormValue("c")
			var requested []struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal([]byte(rawC), &requested); err != nil {
				t.Errorf("invalid c json %q: %v", rawC, err)
			}
			mu.Lock()
			batchSizes = append(batchSizes, len(requested))
			mu.Unlock()

			songs := make([]map[string]any, 0, len(requested))
			for i := len(requested) - 1; i >= 0; i-- {
				tid, _ := strconv.Atoi(requested[i].ID)
				songs = append(songs, map[string]any{
					"id":   tid,
					"name": fmt.Sprintf("Title-%d", tid),
					"ar":   []map[string]any{{"name": fmt.Sprintf("Artist-%d", tid)}},
					"al": map[string]any{
						"name":   fmt.Sprintf("Album-%d", tid),
						"picUrl": fmt.Sprintf("https://img.example.test/%d.jpg", tid),
					},
					"dt": 210000,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":  200,
				"songs": songs,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	srv := rpc.NewServer()
	jar := gateway.NewSessionCookieJar()
	catalog.NewService(jar, catalog.WithBaseURL(ts.URL)).Register(srv)

	var detail contract.PlaylistDetail
	raw := mustResultJSON(
		t,
		srv,
		"catalog.playlist_detail",
		map[string]any{"id": "9001"},
		&detail,
	)
	if bytes.Contains(raw, []byte("privilege")) {
		t.Fatalf("dirty upstream field leaked into output: %s", string(raw))
	}

	mu.Lock()
	gotBatches := append([]int(nil), batchSizes...)
	mu.Unlock()

	wantBatches := []int{500, 500, 185}
	if len(gotBatches) != len(wantBatches) {
		t.Fatalf("expected %d SongDetail batches %v, got %v", len(wantBatches), wantBatches, gotBatches)
	}
	for i := range wantBatches {
		if gotBatches[i] != wantBatches[i] {
			t.Fatalf("batch %d size mismatch: got %d, want %d", i, gotBatches[i], wantBatches[i])
		}
	}

	if detail.Summary.ID != "9001" || detail.Summary.TrackCount != totalTracks {
		t.Fatalf("unexpected playlist summary: %+v", detail.Summary)
	}
	if len(detail.Tracks) != totalTracks {
		t.Fatalf("expected %d tracks, got %d", totalTracks, len(detail.Tracks))
	}
	if detail.Tracks[0].Artists == nil || len(detail.Tracks[0].Artists) != 0 {
		t.Fatalf("expected empty non-nil artists slice on track 0, got %#v", detail.Tracks[0].Artists)
	}
	for i, wantID := range expectedIDs {
		got := detail.Tracks[i]
		if got.ID != wantID {
			t.Fatalf("track index %d order mismatch: got ID %s, want %s", i, got.ID, wantID)
		}
		if got.Title != "Title-"+wantID {
			t.Fatalf("track index %d title mismatch: got %s", i, got.Title)
		}
		if got.ProviderID != contract.NeteaseProviderID {
			t.Fatalf("unexpected provider_id: %s", got.ProviderID)
		}
	}
}

func TestLyricGetExplicitYrcFlagsMergeAndCloudFallback(t *testing.T) {
	var mu sync.Mutex
	capturedV1Form := make(map[string]string)
	legacyCalls := 0
	cloudCalls := 0

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/eapi/song/lyric/v1":
			id := r.FormValue("id")
			mu.Lock()
			if id == "track-yrc-1" {
				for _, k := range []string{"id", "cp", "tv", "lv", "rv", "kv", "yv", "ytv", "yrv"} {
					capturedV1Form[k] = r.FormValue(k)
				}
			}
			mu.Unlock()

			switch id {
			case "track-yrc-1":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":  200,
					"yrc":   map[string]any{"lyric": "[0,1200](0,400,0)Hello (400,800,0)World\n"},
					"ytlrc": map[string]any{"lyric": "[00:00.000]你好世界\n"},
				})
			case "track-cloud-1":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"lrc":  map[string]any{"lyric": ""},
				})
			case "track-cloud-empty":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":    200,
					"nolyric": true,
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200})
			}
		case "/api/song/lyric":
			mu.Lock()
			legacyCalls++
			mu.Unlock()
			id := r.FormValue("id")
			if id == "track-yrc-1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":    200,
					"lrc":     map[string]any{"lyric": "[00:00.00]Hello World\n"},
					"tlyric":  map[string]any{"lyric": "[00:00.00]你好世界（标准）\n"},
					"romalrc": map[string]any{"lyric": "[00:00.00]he-lo wa-ru-do\n"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200})
		case "/weapi/nuser/account/get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    200,
				"profile": map[string]any{"userId": 778899},
			})
		case "/eapi/cloud/lyric/get":
			mu.Lock()
			cloudCalls++
			mu.Unlock()
			if r.FormValue("songId") == "track-cloud-1" && r.FormValue("userId") == "778899" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"lrc":  "[00:01.00]Cloud embedded lyric\n",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "lrc": ""})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	srv := rpc.NewServer()
	catalog.NewService(gateway.NewSessionCookieJar(), catalog.WithBaseURL(ts.URL)).Register(srv)

	var bundle contract.LyricBundle
	mustResultJSON(
		t,
		srv,
		"lyric.get",
		map[string]any{"id": "track-yrc-1", "is_cloud": false},
		&bundle,
	)

	expectedFlags := map[string]string{
		"id":  "track-yrc-1",
		"cp":  "false",
		"tv":  "0",
		"lv":  "0",
		"rv":  "0",
		"kv":  "0",
		"yv":  "1",
		"ytv": "1",
		"yrv": "1",
	}
	mu.Lock()
	for k, want := range expectedFlags {
		if got := capturedV1Form[k]; got != want {
			t.Fatalf("lyric/v1 param %s mismatch: got %q, want %q", k, got, want)
		}
	}
	if legacyCalls == 0 {
		t.Fatalf("expected /api/song/lyric supplement request to be triggered")
	}
	mu.Unlock()

	if bundle.OriginalLrc != "[00:00.00]Hello World\n" {
		t.Fatalf("unexpected original_lrc: %q", bundle.OriginalLrc)
	}
	if bundle.TranslatedLrc == nil || *bundle.TranslatedLrc != "[00:00.00]你好世界（标准）\n" {
		t.Fatalf("unexpected translated_lrc: %v", bundle.TranslatedLrc)
	}
	if bundle.RomanizedLrc == nil || *bundle.RomanizedLrc != "[00:00.00]he-lo wa-ru-do\n" {
		t.Fatalf("unexpected romanized_lrc: %v", bundle.RomanizedLrc)
	}
	if bundle.WordByWordYrc == nil ||
		*bundle.WordByWordYrc != "[0,1200](0,400,0)Hello (400,800,0)World\n" {
		t.Fatalf("unexpected word_by_word_yrc: %v", bundle.WordByWordYrc)
	}
	if bundle.WordTranslatedLrc == nil || *bundle.WordTranslatedLrc != "[00:00.000]你好世界\n" {
		t.Fatalf("unexpected word_translated_lrc: %v", bundle.WordTranslatedLrc)
	}

	var cloudBundle contract.LyricBundle
	mustResultJSON(
		t,
		srv,
		"lyric.get",
		map[string]any{"id": "track-cloud-1", "is_cloud": true},
		&cloudBundle,
	)
	if cloudBundle.OriginalLrc != "[00:01.00]Cloud embedded lyric\n" {
		t.Fatalf("expected cloud fallback lyric, got %q", cloudBundle.OriginalLrc)
	}
	mu.Lock()
	if cloudCalls == 0 {
		t.Fatalf("expected cloud lyric fallback endpoint to be called")
	}
	mu.Unlock()

	var emptyCloud contract.LyricBundle
	mustResultJSON(
		t,
		srv,
		"lyric.get",
		map[string]any{"id": "track-cloud-empty", "is_cloud": true},
		&emptyCloud,
	)
	if emptyCloud.OriginalLrc != "" || emptyCloud.WordByWordYrc != nil {
		t.Fatalf("expected safe empty OriginalLrc, got %+v", emptyCloud)
	}
}

func TestSearchCategoriesCloudPodcastRecommendFMPlaylistsAndScrobble(t *testing.T) {
	loggedIn := false
	var mu sync.Mutex
	var lastScrobbleLogs string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/weapi/cloudsearch/get/web":
			kw := r.FormValue("s")
			tp := r.FormValue("type")
			if kw == "empty-query" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "result": map[string]any{}})
				return
			}
			switch tp {
			case "1":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"result": map[string]any{
						"songCount": 45,
						"songs": []map[string]any{
							{
								"id":   101,
								"name": "Nocturne Op.9",
								"ar":   []map[string]any{{"name": "Chopin"}},
								"al":   map[string]any{"name": "Piano Works", "picUrl": "https://img.example.test/101.jpg"},
								"dt":   262000,
								"alg":  "dirty_alg_tag",
							},
						},
					},
				})
			case "1000":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"result": map[string]any{
						"playlistCount": 1,
						"playlists": []map[string]any{
							{
								"id":          3001,
								"name":        "Classical Evening",
								"coverImgUrl": "https://img.example.test/pl3001.jpg",
								"trackCount":  28,
								"creator":     map[string]any{"nickname": "Listener A"},
							},
						},
					},
				})
			case "1009":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"result": map[string]any{
						"djRadiosCount": 5,
						"djRadios": []map[string]any{
							{
								"id":           79001,
								"name":         "Acoustic Lab Radio",
								"picUrl":       "https://img.example.test/radio79001.jpg",
								"programCount": 16,
								"dj":           map[string]any{"nickname": "Host Claire"},
							},
						},
						"djPrograms": []map[string]any{
							{
								"id":       88001,
								"name":     "Episode Zero",
								"duration": 900000,
								"radio":    map[string]any{"name": "Acoustic Lab Radio"},
								"dj":       map[string]any{"nickname": "Host Claire"},
								"mainSong": map[string]any{"id": 99001},
							},
						},
					},
				})
			case "10":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"result": map[string]any{
						"albumCount": 1,
						"albums": []map[string]any{
							{
								"id":     401,
								"name":   " Goldberg Variations",
								"picUrl": "https://img.example.test/al401.jpg",
								"size":   32,
								"artist": map[string]any{"name": "Glenn Gould"},
							},
						},
					},
				})
			case "100":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"result": map[string]any{
						"artistCount": 1,
						"artists": []map[string]any{
							{
								"id":        501,
								"name":      "Debussy",
								"picUrl":    "https://img.example.test/ar501.jpg",
								"musicSize": 120,
							},
						},
					},
				})
			default:
				t.Errorf("unexpected search type: %s", tp)
			}
		case "/weapi/nuser/account/get":
			mu.Lock()
			isAuth := loggedIn
			mu.Unlock()
			if !isAuth {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "account": nil, "profile": nil})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    200,
				"profile": map[string]any{"userId": 424242},
			})
		case "/weapi/user/playlist":
			uid := r.FormValue("uid")
			if uid == "999999" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "playlist": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"playlist": []map[string]any{
					{
						"id":          6001,
						"name":        "Favorites-" + uid,
						"coverImgUrl": "https://img.example.test/fav.jpg",
						"trackCount":  64,
						"creator":     map[string]any{"nickname": "Owner"},
					},
				},
			})
		case "/weapi/v3/discovery/recommend/songs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"dailySongs": []map[string]any{
						{
							"id":   7001,
							"name": "Morning Sonata",
							"ar":   []map[string]any{{"name": "Ensemble"}},
							"al":   map[string]any{"name": "Dawn", "picUrl": "https://img.example.test/7001.jpg"},
							"dt":   205000,
						},
					},
				},
			})
		case "/weapi/v1/radio/get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": []map[string]any{
					{
						"id":       8001,
						"name":     "FM Jazz Trio",
						"artists":  []map[string]any{{"name": "Bill Evans"}},
						"album":    map[string]any{"name": "Waltz for Debby", "picUrl": "https://img.example.test/8001.jpg"},
						"duration": 240000,
					},
				},
			})
		case "/weapi/v1/cloud/get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    200,
				"count":   12,
				"hasMore": true,
				"data": []map[string]any{
					{
						"songId":   9101,
						"songName": "Fallback Ignored",
						"artist":   "Fallback Ignored",
						"album":    "Fallback Ignored",
						"simpleSong": map[string]any{
							"id":   9101,
							"name": "Cloud Master FLAC",
							"ar":   []map[string]any{{"name": "Studio Quartet"}},
							"al":   map[string]any{"name": "Private Tape", "picUrl": "https://img.example.test/9101.jpg"},
							"dt":   312000,
						},
					},
					{
						"songId":   9102,
						"songName": "Unmatched Vinyl Rip",
						"artist":   "Indie Performer",
						"album":    " Acetates 1974",
					},
				},
			})
		case "/weapi/dj/program/byradio":
			if r.FormValue("radioId") != "79001" {
				t.Errorf("unexpected radioId: %s", r.FormValue("radioId"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"programs": []map[string]any{
					{
						"id":          55001,
						"name":        "Episode 1: Mastering",
						"coverUrl":    "https://img.example.test/ep1.jpg",
						"duration":    1500000,
						"mainTrackId": 66001,
						"radio":       map[string]any{"name": "Acoustic Lab Radio"},
						"dj":          map[string]any{"nickname": "Host Claire"},
						"mainSong":    map[string]any{"id": 66001, "name": "Raw Audio 1"},
					},
					{
						"id":          55002,
						"name":        "Episode 2: Fallback TrackID",
						"duration":    1200000,
						"mainTrackId": 66002,
						"radio":       map[string]any{"name": "Acoustic Lab Radio"},
						"dj":          map[string]any{"nickname": "Host Claire"},
					},
				},
			})
		case "/weapi/feedback/weblog":
			mu.Lock()
			lastScrobbleLogs = r.FormValue("logs")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	srv := rpc.NewServer()
	catalog.NewService(gateway.NewSessionCookieJar(), catalog.WithBaseURL(ts.URL)).Register(srv)

	var trackSearch contract.SearchPage
	rawSearch := mustResultJSON(t, srv, "catalog.search", map[string]any{
		"keywords": "Nocturne",
		"category": "track",
		"limit":    0,
		"offset":   0,
	}, &trackSearch)
	if bytes.Contains(rawSearch, []byte("dirty_alg_tag")) {
		t.Fatalf("search leaked upstream dirty field: %s", string(rawSearch))
	}
	if len(trackSearch.Tracks) != 1 || trackSearch.Tracks[0].ID != "101" ||
		trackSearch.Total != 45 || !trackSearch.HasMore {
		t.Fatalf("unexpected track search page: %+v", trackSearch)
	}
	if trackSearch.Playlists == nil || len(trackSearch.Playlists) != 0 {
		t.Fatalf("expected non-nil empty playlists slice")
	}

	var emptySearch contract.SearchPage
	rawEmpty := mustResultJSON(t, srv, "catalog.search", map[string]any{
		"keywords": "empty-query",
		"category": "track",
		"limit":    30,
		"offset":   0,
	}, &emptySearch)
	if !bytes.Contains(rawEmpty, []byte(`"tracks":[]`)) ||
		!bytes.Contains(rawEmpty, []byte(`"playlists":[]`)) {
		t.Fatalf("expected explicit [] slices in empty search json: %s", string(rawEmpty))
	}

	for _, cat := range []string{"playlist", "album", "artist"} {
		var page contract.SearchPage
		mustResultJSON(t, srv, "catalog.search", map[string]any{
			"keywords": "classic",
			"category": cat,
			"limit":    10,
			"offset":   0,
		}, &page)
		if len(page.Playlists) != 1 {
			t.Fatalf("category %s expected 1 summary item, got %+v", cat, page)
		}
	}

	var podcastSearch contract.SearchPage
	mustResultJSON(t, srv, "catalog.search", map[string]any{
		"keywords": "Acoustic",
		"category": "podcast",
		"limit":    10,
		"offset":   0,
	}, &podcastSearch)
	if len(podcastSearch.Playlists) != 1 || podcastSearch.Playlists[0].ID != "79001" {
		t.Fatalf("expected djRadios mapped to Playlists: %+v", podcastSearch.Playlists)
	}
	if len(podcastSearch.Tracks) != 1 || podcastSearch.Tracks[0].ID != "99001" ||
		!podcastSearch.Tracks[0].IsPodcast {
		t.Fatalf("expected podcast program mapped to Tracks: %+v", podcastSearch.Tracks)
	}

	unauthResp := dispatchRPC(t, srv, "catalog.user_playlists", map[string]any{
		"uid":    nil,
		"limit":  30,
		"offset": 0,
	})
	if unauthResp.Error == nil || unauthResp.Error.Code != contract.ErrCodeNeedLogin {
		t.Fatalf("expected ErrCodeNeedLogin when uid=nil and unauthenticated, got %+v", unauthResp)
	}

	mu.Lock()
	loggedIn = true
	mu.Unlock()

	var playlists []contract.PlaylistSummary
	mustResultJSON(t, srv, "catalog.user_playlists", map[string]any{
		"uid":    nil,
		"limit":  30,
		"offset": 0,
	}, &playlists)
	if len(playlists) != 1 || playlists[0].Title != "Favorites-424242" {
		t.Fatalf("unexpected user playlists: %+v", playlists)
	}

	var emptyPlaylists []contract.PlaylistSummary
	rawEmptyPL := mustResultJSON(t, srv, "catalog.user_playlists", map[string]any{
		"uid":    "999999",
		"limit":  30,
		"offset": 0,
	}, &emptyPlaylists)
	if strings.TrimSpace(string(rawEmptyPL)) != "[]" {
		t.Fatalf("expected empty user_playlists JSON [], got %s", string(rawEmptyPL))
	}

	var daily []contract.TrackSummary
	mustResultJSON(t, srv, "catalog.daily_recommend", map[string]any{}, &daily)
	if len(daily) != 1 || daily[0].ID != "7001" {
		t.Fatalf("unexpected daily_recommend: %+v", daily)
	}

	var fm []contract.TrackSummary
	mustResultJSON(t, srv, "catalog.personal_fm", map[string]any{}, &fm)
	if len(fm) != 1 || fm[0].ID != "8001" || len(fm[0].Artists) != 1 ||
		fm[0].Artists[0] != "Bill Evans" {
		t.Fatalf("unexpected personal_fm: %+v", fm)
	}

	var cloudPage contract.SearchPage
	mustResultJSON(t, srv, "catalog.cloud_tracks", map[string]any{
		"limit":  30,
		"offset": 0,
	}, &cloudPage)
	if cloudPage.Total != 12 || !cloudPage.HasMore || len(cloudPage.Tracks) != 2 {
		t.Fatalf("unexpected cloud_tracks page: %+v", cloudPage)
	}
	if !cloudPage.Tracks[0].IsCloud || cloudPage.Tracks[0].Title != "Cloud Master FLAC" {
		t.Fatalf("unexpected cloud track 0: %+v", cloudPage.Tracks[0])
	}
	if !cloudPage.Tracks[1].IsCloud || cloudPage.Tracks[1].ID != "9102" ||
		cloudPage.Tracks[1].Title != "Unmatched Vinyl Rip" ||
		cloudPage.Tracks[1].Artists[0] != "Indie Performer" ||
		cloudPage.Tracks[1].Album != "Acetates 1974" {
		t.Fatalf("unexpected fallback cloud track 1: %+v", cloudPage.Tracks[1])
	}

	var episodes []contract.TrackSummary
	mustResultJSON(t, srv, "catalog.podcast_episodes", map[string]any{
		"radio_id": "79001",
		"limit":    20,
		"offset":   0,
	}, &episodes)
	if len(episodes) != 2 {
		t.Fatalf("expected 2 podcast episodes, got %d", len(episodes))
	}
	if episodes[0].ID != "66001" || !episodes[0].IsPodcast ||
		episodes[0].Title != "Episode 1: Mastering" ||
		episodes[0].Album != "Acoustic Lab Radio" ||
		len(episodes[0].Artists) != 1 || episodes[0].Artists[0] != "Host Claire" {
		t.Fatalf("unexpected podcast episode 0: %+v", episodes[0])
	}
	if episodes[1].ID != "66002" || !episodes[1].IsPodcast {
		t.Fatalf("expected mainTrackId fallback on episode 1, got %+v", episodes[1])
	}

	var scrobbleRes catalog.ScrobbleResult
	mustResultJSON(t, srv, "track.scrobble", map[string]any{
		"id":             "101",
		"source_id":      "3001",
		"played_seconds": 240,
	}, &scrobbleRes)
	if !scrobbleRes.Ok {
		t.Fatalf("expected scrobble ok=true")
	}
	mu.Lock()
	gotLogs := lastScrobbleLogs
	mu.Unlock()
	if !strings.Contains(gotLogs, `"id":"101"`) ||
		!strings.Contains(gotLogs, `"sourceId":"3001"`) ||
		!strings.Contains(gotLogs, `"time":240`) {
		t.Fatalf("unexpected scrobble logs payload: %s", gotLogs)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestUpstreamInspectionAndValidationViaRoundTripper(t *testing.T) {
	mode := "html502"
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch mode {
		case "html502":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("<html>502 Bad Gateway</html>")),
				Header:     make(http.Header),
			}, nil
		case "rate_limit":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"code":-462,"msg":"risk control"}`)),
				Header:     make(http.Header),
			}, nil
		case "need_login":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"code":301,"msg":"need login"}`)),
				Header:     make(http.Header),
			}, nil
		default:
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"code":200,"data":[]}`)),
				Header:     make(http.Header),
			}, nil
		}
	})

	srv := rpc.NewServer()
	catalog.NewService(gateway.NewSessionCookieJar(), catalog.WithRoundTripper(rt)).Register(srv)

	respHTML := dispatchRPC(t, srv, "catalog.personal_fm", map[string]any{})
	if respHTML.Error == nil || respHTML.Error.Code != contract.ErrCodeUpstreamInvalidResponse {
		t.Fatalf("expected ErrCodeUpstreamInvalidResponse on fake-200 HTML, got %+v", respHTML)
	}

	mode = "rate_limit"
	respRate := dispatchRPC(t, srv, "catalog.daily_recommend", map[string]any{})
	if respRate.Error == nil || respRate.Error.Code != contract.ErrCodeRateLimited {
		t.Fatalf("expected ErrCodeRateLimited on -462, got %+v", respRate)
	}

	mode = "need_login"
	respLogin := dispatchRPC(t, srv, "catalog.cloud_tracks", map[string]any{"limit": 10})
	if respLogin.Error == nil || respLogin.Error.Code != contract.ErrCodeNeedLogin {
		t.Fatalf("expected ErrCodeNeedLogin on 301, got %+v", respLogin)
	}

	mode = "ok_empty"
	var emptyFM []contract.TrackSummary
	rawEmptyFM := mustResultJSON(t, srv, "catalog.personal_fm", map[string]any{}, &emptyFM)
	if strings.TrimSpace(string(rawEmptyFM)) != "[]" {
		t.Fatalf("expected [], got %s", string(rawEmptyFM))
	}

	invalidCases := []struct {
		method string
		params any
	}{
		{"catalog.search", map[string]any{"keywords": "  ", "category": "track"}},
		{"catalog.search", map[string]any{"keywords": "bach", "category": "video"}},
		{"catalog.playlist_detail", map[string]any{"id": ""}},
		{"track.scrobble", map[string]any{"id": "1", "source_id": ""}},
		{"catalog.podcast_episodes", map[string]any{"radio_id": "  "}},
		{"lyric.get", map[string]any{"id": ""}},
	}
	for _, tc := range invalidCases {
		r := dispatchRPC(t, srv, tc.method, tc.params)
		if r.Error == nil || r.Error.Code != contract.ErrCodeInvalidParams {
			t.Fatalf("method %s with %+v expected ErrCodeInvalidParams, got %+v", tc.method, tc.params, r)
		}
	}

	regSrv := rpc.NewServer()
	catalog.RegisterHandlers(regSrv, gateway.NewSessionCookieJar())
	checkRegistered := dispatchRPC(t, regSrv, "catalog.playlist_detail", map[string]any{"id": ""})
	if checkRegistered.Error == nil || checkRegistered.Error.Code != contract.ErrCodeInvalidParams {
		t.Fatalf("RegisterHandlers did not register catalog.playlist_detail: %+v", checkRegistered)
	}
}
