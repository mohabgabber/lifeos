package media

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicservice "lifeos/backend/music/service"
	"net/http"
	"slices"
	"strings"
	"time"
)

func YoutubeWorker(s *platform.Server, ctx context.Context) {
	mediamodel.MediaWorkers(s, ctx, platform.BindHandler(s, runYoutube))
}

func runYoutube(s *platform.Server, parent context.Context, t mediamodel.YoutubeTask) {
	ctx, cancel := context.WithTimeout(parent, 165*time.Minute)
	defer cancel()
	go func() {
		pulse := time.NewTicker(3 * time.Second)
		defer pulse.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pulse.C:
				r, e := s.Db.ExecContext(ctx, `UPDATE media_imports SET available=now()+interval '45 seconds' WHERE id=$1 AND lease=$2 AND state='running'`, t.Id, t.Lease)
				if e != nil {
					cancel()
					return
				}
				if n, _ := r.RowsAffected(); n == 0 {
					cancel()
					return
				}
			}
		}
	}()
	j := &t.Job
	j.Advance()
	attempt := t
	attempt.Job.Items = slices.Clone(j.Items)
	e := processYoutube(s, ctx, &attempt)
	if e == nil || parent.Err() != nil {
		return
	}
	var p platform.Problem
	var reason mediamodel.YoutubeError
	state := "failed"
	delay := 0
	switch {
	case errors.As(e, &reason):
		j.Error = string(reason)
		if (reason == "verification" || reason == "rate-limit") && !j.Retried {
			j.Retried = true
			state, delay = "queued", 16*60
		} else if j.Playlist && len(j.IDs) > 0 && (reason == "unavailable" || reason == "conversion" || reason == "restricted" || reason == "size") {
			j.Failed++
			j.Next++
			j.Advance()
			state = j.State()
		}
	case errors.As(e, &p) && p.Code == 413:
		j.Error = "quota"
	case errors.As(e, &p) && p.Code == 403:
		j.Error = "access"
	case errors.Is(e, context.DeadlineExceeded):
		j.Error = "timeout"
	default:
		j.Error = "worker"
	}
	data, err := t.Seal()
	if err != nil {
		return
	}
	_, _ = s.Db.ExecContext(parent, `UPDATE media_imports SET payload=$3,state=$4,lease='',available=clock_timestamp()+$5::int * interval '1 second' WHERE id=$1 AND lease=$2`, t.Id, t.Lease, data, state, delay)
}

func processYoutube(s *platform.Server, ctx context.Context, t *mediamodel.YoutubeTask) error {
	j := &t.Job
	if j.Error == "verification" || j.Error == "rate-limit" {
		j.Error = ""
	}
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	a, e := t.Access(ctx, tx)
	if e == nil && j.Direct {
		limit, err := mediamodel.DirectMediaLimit(a)
		tx.Rollback()
		if err != nil {
			return err
		}
		return ProcessDirect(s, ctx, t, limit, musicservice.PodcastRead)
	}
	tx.Rollback()
	if e != nil {
		return e
	}
	var key, item string
	var res *http.Response
	var meta mediamodel.YoutubeMeta
	listing := j.Playlist && len(j.IDs) == 0
	if listing {
		response, e := mediamodel.FetchYoutube(ctx, "playlist", j.Source, 0)
		if e != nil {
			return e
		}
		defer response.Body.Close()
		var list struct {
			Title   string
			IDs     []string
			Skipped int
		}
		if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&list) != nil || len(list.IDs) == 0 || len(list.IDs) > 5000 || len(list.Title) > 300 || strings.TrimSpace(list.Title) == "" || list.Skipped < 0 {
			return mediamodel.YoutubeError("unavailable")
		}
		j.Title = list.Title
		if t.App == "cinema" {
			j.Title = strings.ReplaceAll(j.Title, ",", "，")
		}
		j.Skipped = list.Skipped
		seen := map[string]bool{}
		for _, v := range list.IDs {
			if !mediamodel.VideoID.MatchString(v) || seen[v] {
				j.Skipped++
				continue
			}
			j.IDs = append(j.IDs, v)
			seen[v] = true
		}
		if len(j.IDs) == 0 {
			return mediamodel.YoutubeError("unavailable")
		}
		j.Items = make([]string, len(j.IDs))
	} else {
		if j.Next >= len(j.IDs) || j.Next >= len(j.Items) {
			return mediamodel.YoutubeError("unavailable")
		}
		video := j.IDs[j.Next]
		key, e = platform.AppProof(t.App, t.Owner, "youtube", video)
		if e != nil {
			return e
		}
		query := `SELECT s.item FROM media_sources s JOIN cinema_objects x ON s.item=x.id AND s.owner=x.owner AND NOT x.concealed AND x.state='ready' AND x.purpose='video'`
		mode, mime, limit := "mp4", "video/mp4", mediamodel.CinemaTransferSize(a.Quota)
		if t.App == "music" {
			mode, mime, limit = "mp3", "audio/mpeg", min(limit, 1<<30)
			query = `SELECT s.item FROM media_sources s JOIN lifeos_item x ON s.item=x.id AND s.owner=x.owner AND s.app=x.app AND x.kind='track'`
		}
		e = s.Db.QueryRowContext(ctx, query+" WHERE s.owner=$1 AND s.app=$2 AND s.source=$3", t.Owner, t.App, key).Scan(&item)
		if errors.Is(e, sql.ErrNoRows) {
			res, e = mediamodel.FetchYoutube(ctx, mode, video, limit)
			if e != nil {
				return e
			}
			defer res.Body.Close()
			if res.ContentLength < 1 || res.ContentLength > limit || res.Header.Get("Content-Type") != mime {
				return mediamodel.YoutubeError("conversion")
			}
			data, e := base64.StdEncoding.DecodeString(res.Header.Get("X-Metadata"))
			if e != nil || json.Unmarshal(data, &meta) != nil || strings.TrimSpace(meta.Title) == "" || len(meta.Title) > 512 || len(meta.Artist) > 512 || meta.Duration < 0 || meta.Duration > 864000 {
				return mediamodel.YoutubeError("conversion")
			}
		} else if e != nil {
			return e
		}
	}
	// Publish each recording and its playlist entry together. A cancelled job
	// loses its lease and rolls back the entire in-flight recording.
	tx, e = s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a, e = t.Access(ctx, tx)
	if e != nil {
		return e
	}
	if !listing {
		if res != nil {
			if t.App == "music" {
				item, e = importSong(a, meta, res)
			} else {
				item, e = importVideo(a, meta, res)
			}
			if e != nil {
				return e
			}
			_, e = tx.ExecContext(ctx, `INSERT INTO media_sources(owner,app,source,item) VALUES($1,$2,$3,$4) ON CONFLICT(owner,app,source) DO UPDATE SET item=excluded.item`, a.ID, a.App, key, item)
			if e != nil {
				return e
			}
		}
		if !j.Playlist && meta.Title != "" {
			j.Title = meta.Title
		}
		if j.Playlist {
			if e = j.AddToPlaylist(a, item); e != nil {
				return e
			}
		}
		j.Items[j.Next] = item
		j.Advance()
	}
	return t.Publish(ctx, tx)
}
