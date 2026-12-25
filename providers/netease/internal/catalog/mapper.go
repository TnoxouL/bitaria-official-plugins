package catalog

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
)

type flexID string

func (f *flexID) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = flexID(strings.TrimSpace(s))
		return nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&num); err != nil {
		return err
	}
	raw := strings.TrimSpace(num.String())
	if i64, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if i64 <= 0 {
			*f = ""
		} else {
			*f = flexID(strconv.FormatInt(i64, 10))
		}
		return nil
	}
	if flt, err := strconv.ParseFloat(raw, 64); err == nil {
		if flt <= 0 {
			*f = ""
		} else {
			*f = flexID(strconv.FormatInt(int64(flt), 10))
		}
		return nil
	}
	*f = flexID(raw)
	return nil
}

func (f flexID) clean() string {
	s := strings.TrimSpace(string(f))
	if s == "" || s == "0" || strings.HasPrefix(s, "-") {
		return ""
	}
	return s
}

type upstreamArtistRef struct {
	ID   flexID `json:"id"`
	Name string `json:"name"`
}

type upstreamAlbumRef struct {
	ID         flexID `json:"id"`
	Name       string `json:"name"`
	PicURL     string `json:"picUrl"`
	BlurPicURL string `json:"blurPicUrl"`
}

type upstreamSong struct {
	ID         flexID              `json:"id"`
	Name       string              `json:"name"`
	Ar         []upstreamArtistRef `json:"ar"`
	Artists    []upstreamArtistRef `json:"artists"`
	Al         upstreamAlbumRef    `json:"al"`
	Album      upstreamAlbumRef    `json:"album"`
	Dt         int64               `json:"dt"`
	Duration   int64               `json:"duration"`
	PicURL     string              `json:"picUrl"`
	BlurPicURL string              `json:"blurPicUrl"`
	Fee        int                 `json:"fee"`
}

type upstreamCreator struct {
	UserID   flexID `json:"userId"`
	Nickname string `json:"nickname"`
}

type upstreamPlaylist struct {
	ID          flexID          `json:"id"`
	Name        string          `json:"name"`
	CoverImgURL string          `json:"coverImgUrl"`
	PicURL      string          `json:"picUrl"`
	TrackCount  int64           `json:"trackCount"`
	Description string          `json:"description"`
	Creator     upstreamCreator `json:"creator"`
}

type upstreamDjRadio struct {
	ID              flexID          `json:"id"`
	Name            string          `json:"name"`
	PicURL          string          `json:"picUrl"`
	IntervenePicURL string          `json:"intervenePicUrl"`
	CoverURL        string          `json:"coverUrl"`
	ProgramCount    int64           `json:"programCount"`
	TrackCount      int64           `json:"trackCount"`
	DJ              upstreamCreator `json:"dj"`
}

type upstreamAlbumItem struct {
	ID          flexID              `json:"id"`
	Name        string              `json:"name"`
	PicURL      string              `json:"picUrl"`
	BlurPicURL  string              `json:"blurPicUrl"`
	Size        int64               `json:"size"`
	PublishTime int64               `json:"publishTime"`
	Description string              `json:"description"`
	Artist      upstreamArtistRef   `json:"artist"`
	Artists     []upstreamArtistRef `json:"artists"`
}

type upstreamArtistItem struct {
	ID        flexID `json:"id"`
	Name      string `json:"name"`
	PicURL    string `json:"picUrl"`
	Img1v1URL string `json:"img1v1Url"`
	BriefDesc string `json:"briefDesc"`
	MusicSize int64  `json:"musicSize"`
	AlbumSize int64  `json:"albumSize"`
}

type upstreamCloudEntry struct {
	SongID     flexID        `json:"songId"`
	SongName   string        `json:"songName"`
	FileName   string        `json:"fileName"`
	Artist     string        `json:"artist"`
	Album      string        `json:"album"`
	SimpleSong *upstreamSong `json:"simpleSong"`
}

type upstreamDjProgram struct {
	ID           flexID          `json:"id"`
	Name         string          `json:"name"`
	CoverURL     string          `json:"coverUrl"`
	BlurCoverURL string          `json:"blurCoverUrl"`
	Duration     int64           `json:"duration"`
	MainTrackID  flexID          `json:"mainTrackId"`
	Radio        upstreamDjRadio `json:"radio"`
	DJ           upstreamCreator `json:"dj"`
	MainSong     *upstreamSong   `json:"mainSong"`
}

func mapUpstreamSong(raw upstreamSong) (contract.TrackSummary, bool) {
	id := raw.ID.clean()
	if id == "" {
		return contract.TrackSummary{}, false
	}
	artists := collectArtistNames(raw.Ar)
	artistIDs := collectArtistIDs(raw.Ar)
	if len(artists) == 0 {
		artists = collectArtistNames(raw.Artists)
		artistIDs = collectArtistIDs(raw.Artists)
	}
	albumName := firstNonEmpty(raw.Al.Name, raw.Album.Name)
	albumID := nonEmptyPtr(raw.Al.ID.clean(), raw.Album.ID.clean())
	coverURL := nonEmptyPtr(
		raw.Al.PicURL,
		raw.Album.PicURL,
		raw.Al.BlurPicURL,
		raw.Album.BlurPicURL,
		raw.PicURL,
		raw.BlurPicURL,
	)
	dur := raw.Dt
	if dur <= 0 {
		dur = raw.Duration
	}
	return contract.TrackSummary{
		ID:         id,
		ProviderID: contract.NeteaseProviderID,
		Title:      strings.TrimSpace(raw.Name),
		Artists:    artists,
		ArtistIDs:  artistIDs,
		Album:      albumName,
		AlbumID:    albumID,
		CoverURL:   coverURL,
		DurationMs: positiveUint64Ptr(dur),
		IsCloud:     false,
		IsPodcast:   false,
		RequiresVIP: raw.Fee == 1 || raw.Fee == 4,
	}, true
}

func mapUpstreamSongs(items []upstreamSong) []contract.TrackSummary {
	out := make([]contract.TrackSummary, 0, len(items))
	for _, item := range items {
		if mapped, ok := mapUpstreamSong(item); ok {
			out = append(out, mapped)
		}
	}
	return out
}

func mapUpstreamPlaylist(raw upstreamPlaylist) (contract.PlaylistSummary, bool) {
	id := raw.ID.clean()
	if id == "" {
		return contract.PlaylistSummary{}, false
	}
	return contract.PlaylistSummary{
		ID:          id,
		Title:       strings.TrimSpace(raw.Name),
		CoverURL:    nonEmptyPtr(raw.CoverImgURL, raw.PicURL),
		TrackCount:  clampUint32(raw.TrackCount),
		CreatorName: nonEmptyPtr(raw.Creator.Nickname),
		Description: nonEmptyPtr(raw.Description),
		CreatorID:   parsePositiveInt64Ptr(raw.Creator.UserID),
	}, true
}

func mapUpstreamPlaylists(items []upstreamPlaylist) []contract.PlaylistSummary {
	out := make([]contract.PlaylistSummary, 0, len(items))
	for _, item := range items {
		if mapped, ok := mapUpstreamPlaylist(item); ok {
			out = append(out, mapped)
		}
	}
	return out
}

func mapUpstreamDjRadio(raw upstreamDjRadio) (contract.PlaylistSummary, bool) {
	id := raw.ID.clean()
	if id == "" {
		return contract.PlaylistSummary{}, false
	}
	count := raw.ProgramCount
	if count <= 0 {
		count = raw.TrackCount
	}
	return contract.PlaylistSummary{
		ID:          id,
		Title:       strings.TrimSpace(raw.Name),
		CoverURL:    nonEmptyPtr(raw.PicURL, raw.IntervenePicURL, raw.CoverURL),
		TrackCount:  clampUint32(count),
		CreatorName: nonEmptyPtr(raw.DJ.Nickname),
	}, true
}

func mapUpstreamAlbumAsPlaylist(raw upstreamAlbumItem) (contract.PlaylistSummary, bool) {
	id := raw.ID.clean()
	if id == "" {
		return contract.PlaylistSummary{}, false
	}
	creator := strings.TrimSpace(raw.Artist.Name)
	if creator == "" {
		names := collectArtistNames(raw.Artists)
		if len(names) > 0 {
			creator = strings.Join(names, " / ")
		}
	}
	return contract.PlaylistSummary{
		ID:          id,
		Title:       strings.TrimSpace(raw.Name),
		CoverURL:    nonEmptyPtr(raw.PicURL, raw.BlurPicURL),
		TrackCount:  clampUint32(raw.Size),
		CreatorName: nonEmptyPtr(creator),
	}, true
}

func mapUpstreamArtistAsPlaylist(raw upstreamArtistItem) (contract.PlaylistSummary, bool) {
	id := raw.ID.clean()
	if id == "" {
		return contract.PlaylistSummary{}, false
	}
	count := raw.MusicSize
	if count <= 0 {
		count = raw.AlbumSize
	}
	return contract.PlaylistSummary{
		ID:          id,
		Title:       strings.TrimSpace(raw.Name),
		CoverURL:    nonEmptyPtr(raw.PicURL, raw.Img1v1URL),
		TrackCount:  clampUint32(count),
		CreatorName: nil,
	}, true
}

func mapUpstreamCloudEntry(raw upstreamCloudEntry) (contract.TrackSummary, bool) {
	var base contract.TrackSummary
	var hasSimple bool
	if raw.SimpleSong != nil {
		base, hasSimple = mapUpstreamSong(*raw.SimpleSong)
	}
	if !hasSimple {
		base = contract.TrackSummary{
			ProviderID: contract.NeteaseProviderID,
			Artists:    make([]string, 0),
			ArtistIDs:  make([]string, 0),
		}
		if raw.SimpleSong != nil {
			artists := collectArtistNames(raw.SimpleSong.Ar)
			if len(artists) == 0 {
				artists = collectArtistNames(raw.SimpleSong.Artists)
			}
			base.Artists = artists
			base.Title = strings.TrimSpace(raw.SimpleSong.Name)
			base.Album = firstNonEmpty(raw.SimpleSong.Al.Name, raw.SimpleSong.Album.Name)
			base.CoverURL = nonEmptyPtr(
				raw.SimpleSong.Al.PicURL,
				raw.SimpleSong.Album.PicURL,
				raw.SimpleSong.PicURL,
			)
			dur := raw.SimpleSong.Dt
			if dur <= 0 {
				dur = raw.SimpleSong.Duration
			}
			base.DurationMs = positiveUint64Ptr(dur)
		}
	}
	if base.ID == "" {
		base.ID = raw.SongID.clean()
	}
	if base.ID == "" {
		return contract.TrackSummary{}, false
	}
	if base.Title == "" {
		base.Title = firstNonEmpty(raw.SongName, raw.FileName)
	}
	if len(base.Artists) == 0 {
		if fallbackArtist := strings.TrimSpace(raw.Artist); fallbackArtist != "" {
			base.Artists = []string{fallbackArtist}
		} else {
			base.Artists = make([]string, 0)
		}
	}
	if base.Album == "" {
		base.Album = strings.TrimSpace(raw.Album)
	}
	if base.ArtistIDs == nil {
		base.ArtistIDs = make([]string, 0)
	}
	base.ProviderID = contract.NeteaseProviderID
	base.IsCloud = true
	base.IsPodcast = false
	return base, true
}

func mapUpstreamDjProgram(raw upstreamDjProgram) (contract.TrackSummary, bool) {
	trackID := ""
	if raw.MainSong != nil {
		trackID = raw.MainSong.ID.clean()
	}
	if trackID == "" {
		trackID = raw.MainTrackID.clean()
	}
	if trackID == "" {
		return contract.TrackSummary{}, false
	}

	title := strings.TrimSpace(raw.Name)
	if title == "" && raw.MainSong != nil {
		title = strings.TrimSpace(raw.MainSong.Name)
	}

	album := strings.TrimSpace(raw.Radio.Name)
	if album == "" && raw.MainSong != nil {
		album = firstNonEmpty(raw.MainSong.Al.Name, raw.MainSong.Album.Name)
	}

	artists := make([]string, 0, 1)
	if host := strings.TrimSpace(raw.DJ.Nickname); host != "" {
		artists = append(artists, host)
	} else if raw.MainSong != nil {
		artists = collectArtistNames(raw.MainSong.Ar)
		if len(artists) == 0 {
			artists = collectArtistNames(raw.MainSong.Artists)
		}
	}

	var mainSongPic string
	var mainSongDur int64
	if raw.MainSong != nil {
		mainSongPic = firstNonEmpty(
			raw.MainSong.Al.PicURL,
			raw.MainSong.Album.PicURL,
			raw.MainSong.PicURL,
		)
		mainSongDur = raw.MainSong.Dt
		if mainSongDur <= 0 {
			mainSongDur = raw.MainSong.Duration
		}
	}
	coverURL := nonEmptyPtr(
		raw.CoverURL,
		raw.BlurCoverURL,
		raw.Radio.PicURL,
		raw.Radio.CoverURL,
		mainSongPic,
	)
	dur := raw.Duration
	if dur <= 0 {
		dur = mainSongDur
	}

	return contract.TrackSummary{
		ID:         trackID,
		ProviderID: contract.NeteaseProviderID,
		Title:      title,
		Artists:    artists,
		ArtistIDs:  make([]string, 0),
		Album:      album,
		CoverURL:   coverURL,
		DurationMs: positiveUint64Ptr(dur),
		IsCloud:    false,
		IsPodcast:  true,
	}, true
}

func collectArtistNames(refs []upstreamArtistRef) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if name := strings.TrimSpace(r.Name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func collectArtistIDs(refs []upstreamArtistRef) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if id := r.ID.clean(); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func mapUpstreamAlbumSummary(raw upstreamAlbumItem) (contract.AlbumSummary, bool) {
	id := raw.ID.clean()
	if id == "" {
		return contract.AlbumSummary{}, false
	}
	artists := collectArtistNames(raw.Artists)
	if len(artists) == 0 {
		if name := strings.TrimSpace(raw.Artist.Name); name != "" {
			artists = []string{name}
		}
	}
	var pubPtr *int64
	if raw.PublishTime > 0 {
		ts := raw.PublishTime
		pubPtr = &ts
	}
	return contract.AlbumSummary{
		ID:            id,
		Title:         strings.TrimSpace(raw.Name),
		Artists:       artists,
		CoverURL:      nonEmptyPtr(raw.PicURL, raw.BlurPicURL),
		PublishTimeMs: pubPtr,
		TrackCount:    clampUint32(raw.Size),
	}, true
}

func mapUpstreamArtistSummary(raw upstreamArtistItem) (contract.ArtistSummary, bool) {
	id := raw.ID.clean()
	if id == "" {
		return contract.ArtistSummary{}, false
	}
	return contract.ArtistSummary{
		ID:         id,
		Name:       strings.TrimSpace(raw.Name),
		AvatarURL:  nonEmptyPtr(raw.PicURL, raw.Img1v1URL),
		BriefDesc:  nonEmptyPtr(raw.BriefDesc),
		MusicCount: clampUint32(raw.MusicSize),
		AlbumCount: clampUint32(raw.AlbumSize),
	}, true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func nonEmptyPtr(values ...string) *string {
	val := firstNonEmpty(values...)
	if val == "" {
		return nil
	}
	return &val
}

func positiveUint64Ptr(v int64) *uint64 {
	if v <= 0 {
		return nil
	}
	u := uint64(v)
	return &u
}

func clampUint32(v int64) uint32 {
	if v <= 0 {
		return 0
	}
	if v > int64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(v)
}

func parsePositiveInt64Ptr(raw flexID) *int64 {
	cleaned := raw.clean()
	if cleaned == "" {
		return nil
	}
	val, err := strconv.ParseInt(cleaned, 10, 64)
	if err != nil || val <= 0 {
		return nil
	}
	return &val
}
