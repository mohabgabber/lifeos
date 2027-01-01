package model

import (
	"encoding/json"
	"io"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"slices"
)

func WriteYoutube(res *http.Response, write func([]byte, int64) error) error {
	buf := make([]byte, platform.AppChunk)
	for off := int64(0); off < res.ContentLength; off += platform.AppChunk {
		b := buf[:min(int64(platform.AppChunk), res.ContentLength-off)]
		if _, e := io.ReadFull(res.Body, b); e != nil {
			return e
		}
		if e := write(b, off); e != nil {
			return e
		}
	}
	return nil
}

func YoutubeActor(a platform.AppRequest) cinemamodel.CinemaActor {
	return cinemamodel.CinemaActor{Member: a.Member, Quota: a.Quota, Age: 18, Enabled: true}
}

func (j *youtubeJob) AddToPlaylist(a platform.AppRequest, item string) error {
	if a.App == "cinema" {
		actor := YoutubeActor(a)
		x, e := cinemamodel.CinemaOne(a.Ctx, a.Tx, actor, item, true)
		if e != nil {
			return e
		}
		if !x.Owned || x.State != "ready" {
			return platform.Forbidden
		}
		p := x.Progress
		if !slices.Contains(p.Playlists, j.Title) {
			p.Playlists = append(p.Playlists, j.Title)
		}
		if p.PlaylistOrder == nil {
			p.PlaylistOrder = map[string]int{}
		}
		p.PlaylistOrder[j.Title] = j.Next + 1
		return cinemamodel.CinemaStoreProgress(a.Ctx, a.Tx, actor, item, p)
	}
	x := platform.AppItem{Kind: "playlist", Audience: "private"}
	mix := musicmodel.MusicMix{Name: j.Title}
	if j.Mix != "" {
		var e error
		x, e = a.Get(j.Mix, true)
		if e != nil {
			return e
		}
		if !x.Owned || x.Kind != "playlist" || x.Audience != "private" || json.Unmarshal(x.Data, &mix) != nil || mix.Rule != "" {
			return platform.Forbidden
		}
	}
	if slices.Contains(mix.IDs, item) {
		return nil
	}
	if len(mix.IDs) >= 5000 {
		return YoutubeError("playlist-size")
	}
	// Insert retried tracks before the next completed item without replacing user edits.
	after := map[string]bool{}
	for _, id := range j.Items[j.Next+1:] {
		if id != "" {
			after[id] = true
		}
	}
	index := len(mix.IDs)
	for n, id := range mix.IDs {
		if after[id] {
			index = n
			break
		}
	}
	mix.IDs = slices.Insert(mix.IDs, index, item)
	saved, e := a.Save(x, mix)
	if e == nil {
		j.Mix = saved.ID
	}
	return e
}
