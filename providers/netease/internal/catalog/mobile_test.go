package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/gateway"
)

func TestMobileDiscoveryAndInteractionEndpoints(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(pathTrackLike, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("trackId") != "186016" || r.FormValue("like") != "true" {
			t.Errorf("unexpected like form: %v", r.Form)
		}
		_, _ = w.Write([]byte(`{"code":200}`))
	})
	mux.HandleFunc(pathAccountInfo, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"account":{"id":42}}`))
	})
	mux.HandleFunc(pathLikedIDs, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("uid") != "42" {
			t.Errorf("expected uid 42, got %q", r.FormValue("uid"))
		}
		_, _ = w.Write([]byte(`{"code":200,"ids":[186016,28949129]}`))
	})
	mux.HandleFunc(pathPlaylistSub, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200}`))
	})
	mux.HandleFunc(pathIntelligenceList, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":[{"songInfo":{"id":101,"name":"Heart","ar":[{"id":9,"name":"Jay"}],"al":{"id":88,"name":"Alb"},"dt":200000}}]
		}`))
	})
	mux.HandleFunc(pathRecommendRes, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"recommend":[{"id":555,"name":"Daily Mix","trackCount":30}]}`))
	})
	mux.HandleFunc(pathToplist, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"list":[{"id":19723756,"name":"Soaring","trackCount":100}]}`))
	})
	mux.HandleFunc(pathArtistDetailBase+"9", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"artist":{"id":9,"name":"Jay","briefDesc":"Singer","musicSize":120,"albumSize":15},
			"hotSongs":[{"id":186016,"name":"Sunny","ar":[{"id":9,"name":"Jay"}],"al":{"id":88,"name":"Ye"},"dt":269000}]
		}`))
	})
	mux.HandleFunc(pathArtistAlbumsBase+"9", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"hotAlbums":[{"id":88,"name":"Ye","size":11,"publishTime":1059667200000,"artist":{"id":9,"name":"Jay"}}]
		}`))
	})
	mux.HandleFunc(pathAlbumDetailBase+"88", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"album":{"id":88,"name":"Ye","description":"Classic","size":11,"artist":{"id":9,"name":"Jay"}},
			"songs":[{"id":186016,"name":"Sunny","ar":[{"id":9,"name":"Jay"}],"al":{"id":88,"name":"Ye"},"dt":269000}]
		}`))
	})
	mux.HandleFunc(pathRecentSongs, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{"list":[{"data":{"id":777,"name":"Recent","ar":[{"id":1,"name":"A"}],"al":{"id":2,"name":"B"},"dt":180000}}]}
		}`))
	})
	mux.HandleFunc(pathSubbedPodcasts, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"djRadios":[{"id":9001,"name":"Tech Talk","programCount":45,"dj":{"nickname":"Host"}}]
		}`))
	})
	mux.HandleFunc(pathPersonalRoaming, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{"aiDjResources":[{"value":{"songData":{
				"id":321,"name":"Roam","ar":[{"id":5,"name":"DJ"}],"al":{"id":6,"name":"Mix"},"dt":210000
			}}}]}
		}`))
	})
	mux.HandleFunc(pathCommentList, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("threadId") != "R_SO_4_186016" {
			t.Errorf("unexpected threadId: %q", r.FormValue("threadId"))
		}
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{
				"comments":[{
					"commentId":999,"content":"Great","time":1700000000000,"likedCount":50,
					"user":{"userId":7,"nickname":"Bob"},"showFloorComment":{"replyCount":3}
				}],
				"totalCount":100,"hasMore":true,"cursor":"normalHot#20"
			}
		}`))
	})
	mux.HandleFunc(pathCommentFloor, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{
				"ownerComment":{
					"commentId":999,"content":"Great","time":1700000000000,
					"likedCount":50,"user":{"userId":7,"nickname":"Bob"}
				},
				"comments":[{
					"commentId":1000,"content":"Agree","time":1700000001000,
					"likedCount":2,"user":{"userId":8,"nickname":"Amy"}
				}],
				"totalCount":1,"hasMore":false,"time":1700000001000
			}
		}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc := NewService(gateway.NewSessionCookieJar(), WithBaseURL(srv.URL))
	ctx := context.Background()

	likeRes, err := svc.TrackLike(ctx, TrackLikeParams{ID: "186016", Like: true})
	if err != nil || !likeRes.Ok {
		t.Fatalf("TrackLike failed: %v", err)
	}
	ids, err := svc.LikedIDs(ctx, LikedIDsParams{})
	if err != nil || len(ids) != 2 || ids[0] != "186016" {
		t.Fatalf("LikedIDs unexpected: %v %v", ids, err)
	}
	subRes, err := svc.PlaylistSubscribe(ctx, PlaylistSubscribeParams{ID: "555", Subscribe: true})
	if err != nil || !subRes.Ok {
		t.Fatalf("PlaylistSubscribe failed: %v", err)
	}
	intel, err := svc.IntelligenceList(ctx, IntelligenceListParams{SongID: "186016", PlaylistID: "555"})
	if err != nil || len(intel) != 1 || intel[0].ID != "101" || len(intel[0].ArtistIDs) != 1 {
		t.Fatalf("IntelligenceList unexpected: %+v %v", intel, err)
	}
	rec, err := svc.RecommendPlaylists(ctx)
	if err != nil || len(rec) != 1 || rec[0].ID != "555" {
		t.Fatalf("RecommendPlaylists unexpected: %+v %v", rec, err)
	}
	tops, err := svc.Toplists(ctx)
	if err != nil || len(tops) != 1 || tops[0].ID != "19723756" {
		t.Fatalf("Toplists unexpected: %+v %v", tops, err)
	}
	artist, err := svc.ArtistDetail(ctx, ArtistDetailParams{ID: "9"})
	if err != nil || artist.Artist.Name != "Jay" || len(artist.HotTracks) != 1 || len(artist.Albums) != 1 {
		t.Fatalf("ArtistDetail unexpected: %+v %v", artist, err)
	}
	album, err := svc.AlbumDetail(ctx, AlbumDetailParams{ID: "88"})
	if err != nil || album.Summary.Title != "Ye" || len(album.Tracks) != 1 {
		t.Fatalf("AlbumDetail unexpected: %+v %v", album, err)
	}
	recent, err := svc.RecentTracks(ctx, RecentTracksParams{})
	if err != nil || len(recent) != 1 || recent[0].ID != "777" {
		t.Fatalf("RecentTracks unexpected: %+v %v", recent, err)
	}
	pods, err := svc.SubscribedPodcasts(ctx, SubscribedPodcastsParams{})
	if err != nil || len(pods) != 1 || pods[0].ID != "9001" {
		t.Fatalf("SubscribedPodcasts unexpected: %+v %v", pods, err)
	}
	roam, err := svc.PersonalRoaming(ctx)
	if err != nil || len(roam) != 1 || roam[0].ID != "321" {
		t.Fatalf("PersonalRoaming unexpected: %+v %v", roam, err)
	}
	comments, err := svc.CommentList(ctx, CommentListParams{
		ResourceType: contract.CommentResourceTrack,
		ResourceID:   "186016",
		Sort:         contract.CommentSortHot,
	})
	if err != nil || len(comments.Comments) != 1 || comments.Comments[0].ReplyCount != 3 {
		t.Fatalf("CommentList unexpected: %+v %v", comments, err)
	}
	floor, err := svc.CommentFloor(ctx, CommentFloorParams{
		ResourceType:    contract.CommentResourceTrack,
		ResourceID:      "186016",
		ParentCommentID: "999",
	})
	if err != nil || floor.OwnerComment == nil || len(floor.Comments) != 1 {
		t.Fatalf("CommentFloor unexpected: %+v %v", floor, err)
	}
	rawJSON, err := json.Marshal(comments)
	if err != nil || len(rawJSON) == 0 {
		t.Fatalf("marshal comments failed: %v", err)
	}
}

func TestPersonalRoamingFallsBackToPersonalFM(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(pathPersonalRoaming, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"data":{"aiDjResources":[]}}`))
	})
	mux.HandleFunc(pathPersonalFM, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"data":[{"id":404,"name":"FM Fallback","ar":[],"al":{"name":"FM"}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc := NewService(gateway.NewSessionCookieJar(), WithBaseURL(srv.URL))
	tracks, err := svc.PersonalRoaming(context.Background())
	if err != nil || len(tracks) != 1 || tracks[0].ID != "404" {
		t.Fatalf("expected FM fallback, got %+v %v", tracks, err)
	}
}

func TestTrackQualitiesReturnsOnlyAvailablePureTiers(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(pathMusicDetail, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("songId") != "210049" {
			t.Errorf("unexpected songId: %q", r.FormValue("songId"))
		}
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{
				"l":{"br":128000,"size":4000000,"sr":44100,"vd":-52333.0},
				"sq":{"br":948000,"size":34000000,"sr":44100,"vd":-56815.0},
				"hr":null,
				"jm":{"br":5532000,"size":203000000,"sr":192000,"vd":-9.6428},
				"je":{"br":3123000,"size":115000000,"sr":96000,"vd":-9.6314}
			}
		}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc := NewService(gateway.NewSessionCookieJar(), WithBaseURL(srv.URL))
	opts, err := svc.TrackQualities(context.Background(), TrackQualitiesParams{ID: "210049"})
	if err != nil {
		t.Fatalf("TrackQualities failed: %v", err)
	}
	if len(opts) != 4 {
		t.Fatalf("expected 4 available tiers, got %+v", opts)
	}
	if opts[0].Tier != "standard" || opts[1].Tier != "lossless" ||
		opts[2].Tier != "jyeffect" || opts[3].Tier != "jymaster" {
		t.Fatalf("unexpected tiers: %+v", opts)
	}
	if opts[1].IsAiRemaster {
		t.Fatalf("expected lossless to be native, got %+v", opts[1])
	}
	if !opts[2].IsAiRemaster || !opts[3].IsAiRemaster {
		t.Fatalf("expected jyeffect and upsampled jymaster to be AI remasters, got %+v", opts)
	}
	if opts[3].SampleRateHz == nil || *opts[3].SampleRateHz != 192000 {
		t.Fatalf("expected 192000 Hz for jymaster, got %+v", opts[3])
	}
}
