package media

import (
	"encoding/json"
	cinemapkg "lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/http"
)

func importSong(a platform.AppRequest, m mediamodel.YoutubeMeta, res *http.Response) (string, error) {
	source := "youtube/"
	if m.Direct {
		source = "direct/"
	}
	begin, e := musicservice.MusicBegin(a, musicservice.MusicInput{Name: m.Title, Size: res.ContentLength, Fingerprint: source + platform.RandomID()})
	if e != nil {
		return "", e
	}
	f, e := a.File(begin.(platform.Fields)["id"].(string))
	if e != nil {
		return "", e
	}
	e = mediamodel.WriteYoutube(res, func(b []byte, off int64) error { f.Received = off; return a.WriteFile(f, b) })
	if e != nil {
		return "", e
	}
	out, e := musicservice.MusicFinish(a, musicservice.MusicInput{ID: f.ID})
	if e != nil {
		return "", e
	}
	x, e := a.Get(f.Item, true)
	if e != nil {
		return "", e
	}
	if existing, ok := out.(platform.Fields)["duplicate"].(string); ok {
		return existing, a.Erase(x.ID, x.Version)
	}
	var track musicmodel.Recording
	if e = json.Unmarshal(x.Data, &track); e != nil {
		return "", e
	}
	if m.Direct {
		if !m.Explicit || track.Title == m.Title {
			return x.ID, nil
		}
	} else {
		track.Artist = m.Artist
	}
	track.Title = m.Title
	if m.Duration > 0 {
		track.Duration = m.Duration
	}
	if !track.Valid() {
		return "", mediamodel.YoutubeError("conversion")
	}
	_, e = a.Save(x, track)
	return x.ID, e
}

func importVideo(a platform.AppRequest, m mediamodel.YoutubeMeta, res *http.Response) (string, error) {
	actor := mediamodel.YoutubeActor(a)
	if m.Concealed {
		if !m.Direct {
			return "", platform.Forbidden
		}
		actor.Proof = "vault"
	}
	source, tags := "youtube/", "YouTube"
	if m.Direct {
		source, tags = "direct/", "Direct import"
	}
	begin, e := cinemapkg.CinemaBegin(a.Ctx, a.Tx, actor, cinemapkg.CinemaInput{Purpose: "video", Size: res.ContentLength, Fingerprint: source + platform.RandomID(), Metadata: cinemamodel.CinemaMeta{Title: m.Title, Kind: "Film", Age: 18, Cast: m.Artist, Tags: tags}})
	if e != nil {
		return "", e
	}
	id := begin.(platform.Fields)["id"].(string)
	e = mediamodel.WriteYoutube(res, func(b []byte, off int64) error {
		_, e := cinemamodel.CinemaWrite(a.Ctx, a.Tx, actor, id, off, b)
		return e
	})
	if e != nil {
		return "", e
	}
	out, e := cinemapkg.CinemaFinish(a.Ctx, a.Tx, actor, cinemapkg.CinemaInput{ID: id})
	if e != nil {
		return "", e
	}
	if existing, ok := out.(platform.Fields)["duplicate"].(string); ok {
		_, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM cinema_objects WHERE id=$1 AND owner=$2 AND state='pending'", id, a.ID)
		return existing, e
	}
	return id, nil
}
