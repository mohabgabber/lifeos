package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
)

func writeYoutube(res *http.Response, write func([]byte, int64) error) error {
	buf := make([]byte, appChunk)
	for off := int64(0); off < res.ContentLength; off += appChunk {
		b := buf[:min(int64(appChunk), res.ContentLength-off)]
		if _, e := io.ReadFull(res.Body, b); e != nil {
			return e
		}
		if e := write(b, off); e != nil {
			return e
		}
	}
	return nil
}
func importSong(a appRequest, m youtubeMeta, res *http.Response) (string, error) {
	source := "youtube/"
	if m.direct {
		source = "direct/"
	}
	begin, e := musicBegin(a, musicInput{Name: m.Title, Size: res.ContentLength, Fingerprint: source + randomID()})
	if e != nil {
		return "", e
	}
	f, e := a.file(begin.(fields)["id"].(string))
	if e != nil {
		return "", e
	}
	e = writeYoutube(res, func(b []byte, off int64) error { f.Received = off; return a.writeFile(f, b) })
	if e != nil {
		return "", e
	}
	out, e := musicFinish(a, musicInput{ID: f.ID})
	if e != nil {
		return "", e
	}
	x, e := a.get(f.item, true)
	if e != nil {
		return "", e
	}
	if existing, ok := out.(fields)["duplicate"].(string); ok {
		return existing, a.erase(x.ID, x.Version)
	}
	var track recording
	if e = json.Unmarshal(x.Data, &track); e != nil {
		return "", e
	}
	if m.direct {
		if !m.explicit || track.Title == m.Title {
			return x.ID, nil
		}
	} else {
		track.Artist = m.Artist
	}
	track.Title = m.Title
	if m.Duration > 0 {
		track.Duration = m.Duration
	}
	if !track.valid() {
		return "", youtubeError("conversion")
	}
	_, e = a.save(x, track)
	return x.ID, e
}
func youtubeActor(a appRequest) cinemaActor {
	return cinemaActor{member: a.member, quota: a.Quota, age: 18, enabled: true}
}
func importVideo(a appRequest, m youtubeMeta, res *http.Response) (string, error) {
	actor := youtubeActor(a)
	if m.concealed {
		if !m.direct {
			return "", forbidden
		}
		actor.proof = "vault"
	}
	source, tags := "youtube/", "YouTube"
	if m.direct {
		source, tags = "direct/", "Direct import"
	}
	begin, e := cinemaBegin(a.ctx, a.tx, actor, cinemaInput{Purpose: "video", Size: res.ContentLength, Fingerprint: source + randomID(), Metadata: cinemaMeta{Title: m.Title, Kind: "Film", Age: 18, Cast: m.Artist, Tags: tags}})
	if e != nil {
		return "", e
	}
	id := begin.(fields)["id"].(string)
	e = writeYoutube(res, func(b []byte, off int64) error { _, e := cinemaWrite(a.ctx, a.tx, actor, id, off, b); return e })
	if e != nil {
		return "", e
	}
	out, e := cinemaFinish(a.ctx, a.tx, actor, cinemaInput{ID: id})
	if e != nil {
		return "", e
	}
	if existing, ok := out.(fields)["duplicate"].(string); ok {
		_, e = a.tx.ExecContext(a.ctx, "DELETE FROM cinema_objects WHERE id=$1 AND owner=$2 AND state='pending'", id, a.ID)
		return existing, e
	}
	return id, nil
}

func (j *youtubeJob) addToPlaylist(a appRequest, item string) error {
	if a.App == "cinema" {
		actor := youtubeActor(a)
		x, e := cinemaOne(a.ctx, a.tx, actor, item, true)
		if e != nil {
			return e
		}
		if !x.Owned || x.State != "ready" {
			return forbidden
		}
		p := x.Progress
		if !slices.Contains(p.Playlists, j.Title) {
			p.Playlists = append(p.Playlists, j.Title)
		}
		if p.PlaylistOrder == nil {
			p.PlaylistOrder = map[string]int{}
		}
		p.PlaylistOrder[j.Title] = j.Next + 1
		return cinemaStoreProgress(a.ctx, a.tx, actor, item, p)
	}
	x := appItem{Kind: "playlist", Audience: "private"}
	mix := musicMix{Name: j.Title}
	if j.Mix != "" {
		var e error
		x, e = a.get(j.Mix, true)
		if e != nil {
			return e
		}
		if !x.Owned || x.Kind != "playlist" || x.Audience != "private" || json.Unmarshal(x.Data, &mix) != nil || mix.Rule != "" {
			return forbidden
		}
	}
	if slices.Contains(mix.IDs, item) {
		return nil
	}
	if len(mix.IDs) >= 5000 {
		return youtubeError("playlist-size")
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
	saved, e := a.save(x, mix)
	if e == nil {
		j.Mix = saved.ID
	}
	return e
}
