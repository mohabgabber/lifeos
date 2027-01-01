package media

import (
	"context"
	"errors"
	"io"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"net/http"
	"time"
)

func ProcessDirect(s *platform.Server, ctx context.Context, t *mediamodel.YoutubeTask, limit int64, fetch mediamodel.DirectFetch) error {
	if limit <= 0 {
		return mediamodel.YoutubeError("quota")
	}
	conn, e := s.Db.Conn(ctx)
	if e != nil {
		return e
	}
	defer conn.Close()
	if _, e = conn.ExecContext(ctx, "CREATE TEMP TABLE direct_parts(part bigint PRIMARY KEY,data bytea NOT NULL)"); e != nil {
		return e
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(cleanup, "DROP TABLE IF EXISTS pg_temp.direct_parts")
	}()
	accept := "video/*"
	if t.App == "music" {
		accept = "audio/*"
	}
	headers := http.Header{"Accept": {accept}, "User-Agent": {"LifeOS Media Import"}}
	j := &t.Job
	j.Bytes, j.TotalBytes, j.Rate = 0, 0, 0
	ctx, cancelRead := context.WithCancel(ctx)
	defer cancelRead()
	e = mediamodel.FollowDirect(ctx, t.App, j.Source, headers, fetch, func(res *http.Response) error {
		idle := time.AfterFunc(90*time.Second, cancelRead)
		defer idle.Stop()
		last := time.Now()
		var previous int64
		j.TotalBytes = max(0, res.ContentLength)
		size, err := mediamodel.ReadDirectMedia(t.App, res, limit, func(part []byte, offset int64) error {
			idle.Reset(90 * time.Second)
			n := offset / platform.AppChunk
			data, err := t.Crypt(platform.FileAAD("direct/"+t.Id, n), part, true)
			if err != nil {
				return err
			}
			if _, err = conn.ExecContext(ctx, "INSERT INTO pg_temp.direct_parts VALUES($1,$2)", n, data); err != nil {
				return err
			}
			j.Bytes = offset + int64(len(part))
			if elapsed := time.Since(last); elapsed >= 2*time.Second || j.Bytes == j.TotalBytes {
				j.Rate = int(float64(j.Bytes-previous) / elapsed.Seconds())
				previous, last = j.Bytes, time.Now()
				raw, err := t.Seal()
				if err != nil {
					return err
				}
				result, err := conn.ExecContext(ctx, "UPDATE media_imports SET payload=$3 WHERE id=$1 AND lease=$2 AND state='running'", t.Id, t.Lease, raw)
				if err != nil {
					return err
				}
				if changed, _ := result.RowsAffected(); changed != 1 {
					return context.Canceled
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		j.Bytes, j.TotalBytes, j.Rate = size, size, 0
		return nil
	})
	if e != nil {
		var reason mediamodel.YoutubeError
		if errors.As(e, &reason) {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return mediamodel.YoutubeError("unavailable")
	}
	tx, e := conn.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a, e := t.Access(ctx, tx)
	if e != nil {
		return e
	}
	response := &http.Response{ContentLength: j.Bytes, Body: io.NopCloser(&mediamodel.DirectReader{Ctx: ctx, Tx: tx, Task: t})}
	meta := mediamodel.YoutubeMeta{Title: j.Title, Direct: true, Explicit: j.ExplicitTitle, Concealed: t.Concealed}
	var id string
	if t.App == "music" {
		id, e = importSong(a, meta, response)
	} else {
		id, e = importVideo(a, meta, response)
	}
	if e != nil {
		var p platform.Problem
		if errors.As(e, &p) && (p.Code == 415 || p.Code == 400) {
			return mediamodel.YoutubeError("format")
		}
		return e
	}
	j.Items[0] = id
	j.Source = ""
	j.Advance()
	return t.Publish(ctx, tx)
}
