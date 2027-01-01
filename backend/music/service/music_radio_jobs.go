package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"time"
)

func RadioWorker(s *platform.Server, ctx context.Context) {
	ticker := time.NewTicker(12 * time.Second)
	defer ticker.Stop()
	slots := make(chan struct{}, 3)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		musicmodel.LiveTitles.Range(func(k, v any) bool {
			if time.Since(v.(musicmodel.OnAir).At) > 10*time.Minute {
				musicmodel.LiveTitles.Delete(k)
			}
			return true
		})
		_, _ = s.Db.ExecContext(ctx, `UPDATE radio_job SET state='failed' WHERE state='recording' AND touched<now()-interval '2 minutes' OR state='scheduled' AND due<now()-interval '3 minutes'`)
		_, _ = s.Db.ExecContext(ctx, `DELETE FROM radio_part WHERE job IN(SELECT id FROM radio_job WHERE state<>'recording')`)
		_, _ = s.Db.ExecContext(ctx, `DELETE FROM radio_job WHERE due<now()-interval '60 days' AND state NOT IN ('scheduled','recording')`)
		cutoff := time.Now()
		if musicmodel.FilterDueRadio(s, ctx, cutoff) != nil {
			continue
		}
		_, _ = s.Db.ExecContext(ctx, `WITH fired AS (UPDATE radio_job SET state='ringing' WHERE id IN (SELECT j.id`+musicmodel.AllowedRadio+`AND j.due<=$1 AND j.kind='alarm' AND j.state='scheduled') RETURNING owner,id)
 INSERT INTO lifeos_notice(member,app,event,subject) SELECT owner,'music','radio-alarm',id FROM fired ON CONFLICT DO NOTHING`, cutoff)
		for len(slots) < cap(slots) {
			var id string
			if e := s.Db.QueryRowContext(ctx, `UPDATE radio_job SET state='recording',touched=now() WHERE id=(SELECT j.id`+musicmodel.AllowedRadio+`AND j.kind='record' AND j.state='scheduled' AND j.due<=$1 ORDER BY due LIMIT 1 FOR UPDATE OF j SKIP LOCKED) RETURNING id`, cutoff).Scan(&id); e != nil {
				break
			}
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				if captureRadio(s, ctx, id) != nil {
					_, _ = s.Db.ExecContext(ctx, "UPDATE radio_job SET state='failed' WHERE id=$1 AND state='recording'", id)
				}
			}()
		}
	}
}

func captureRadio(s *platform.Server, ctx context.Context, id string) error {
	var owner, station string
	var minutes, quota int
	if err := s.Db.QueryRowContext(ctx, "SELECT j.owner,j.station,j.minutes,coalesce(p.quota_mb,2048)"+musicmodel.AllowedRadio+"AND j.id=$1 AND j.state='recording'", id).Scan(&owner, &station, &minutes, &quota); err != nil {
		return err
	}
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "music", Quota: quota}}
	_, origin, e := musicmodel.PodcastAddress(a, station)
	_ = tx.Rollback()
	if e != nil {
		return e
	}
	timer, stop := context.WithTimeout(ctx, time.Duration(minutes)*time.Minute)
	defer stop()
	var total int64
	var count int
	var header []byte
	hash := sha256.New()
	failures := 0
	for timer.Err() == nil {
		before := total
		err := PodcastRead(timer, origin, http.Header{"Accept": {"audio/*"}}, func(res *http.Response) error {
			if e := musicmodel.TuneRadio(res, station); e != nil {
				return e
			}
			chunk := make([]byte, platform.AppChunk)
			for {
				n, rerr := io.ReadAtLeast(res.Body, chunk, 32<<10)
				if n > 0 {
					if total+int64(n) > int64(quota)<<20 {
						return platform.Forbidden
					}
					if len(header) < 262144 {
						header = append(header, chunk[:min(n, 262144-len(header))]...)
					}
					b, e := platform.AppSeal("music", owner, platform.FileAAD(id, int64(count)), chunk[:n], true)
					if e != nil {
						return e
					}
					result, e := s.Db.ExecContext(ctx, `WITH active AS (UPDATE radio_job SET touched=now(),bytes=bytes+$2 WHERE id IN (SELECT j.id`+musicmodel.AllowedRadio+`AND j.id=$1 AND j.state='recording') RETURNING id) INSERT INTO radio_part(job,part,sealed) SELECT id,$3,$4 FROM active`, id, n, count, b)
					if e != nil {
						return e
					}
					if wrote, _ := result.RowsAffected(); wrote != 1 {
						return platform.Forbidden
					}
					hash.Write(chunk[:n])
					count++
					total += int64(n)
				}
				if rerr != nil {
					return rerr
				}
			}
		})
		if errors.Is(err, platform.Forbidden) {
			return err
		}
		if timer.Err() != nil {
			break
		}
		if total == before {
			failures++
		} else {
			failures = 0
		}
		if failures > 3 {
			return errors.New("station offline")
		}
		select {
		case <-time.After(time.Second * 2):
		case <-timer.Done():
		}
	}
	if ctx.Err() != nil || total < 1024 {
		return errors.New("recording incomplete")
	}
	tags, mime := musicmodel.InspectAudio(header, total)
	if mime == "" {
		return errors.New("unsupported audio")
	}
	tx, e = s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a.Tx = tx
	if e = tx.QueryRowContext(ctx, "SELECT coalesce(p.quota_mb,2048)"+musicmodel.AllowedRadio+"AND j.id=$1 AND j.state='recording' FOR UPDATE OF j", id).Scan(&a.Quota); e != nil {
		return e
	}
	src, e := a.Get(station, false)
	if e != nil {
		return e
	}
	var m musicmodel.Recording
	if e = json.Unmarshal(src.Data, &m); e != nil {
		return e
	}
	tags.Title = m.Title + " · " + time.Now().UTC().Format("02 Jan 15:04 UTC")
	tags.Artist = m.Title
	tags.Album = "Radio recordings"
	x, e := a.Personal("track", id)
	if e != nil {
		return e
	}
	x, e = a.Save(x, musicmodel.Recording{MusicTags: tags})
	if e != nil {
		return e
	}
	f, e := a.BeginFile(x.ID, "original", id, total)
	if e != nil {
		return e
	}
	buf := make([]byte, 0, platform.AppChunk*2)
	for i := 0; i < count; i++ {
		var sealed []byte
		if e = tx.QueryRowContext(ctx, "SELECT sealed FROM radio_part WHERE job=$1 AND part=$2", id, i).Scan(&sealed); e != nil {
			return e
		}
		b, e := platform.AppSeal("music", owner, platform.FileAAD(id, int64(i)), sealed, false)
		if e != nil {
			return e
		}
		buf = append(buf, b...)
		for len(buf) >= int(platform.AppChunk) || i == count-1 && len(buf) > 0 {
			size := min(len(buf), int(platform.AppChunk))
			if e = a.WriteFile(f, buf[:size]); e != nil {
				return e
			}
			f.Received += int64(size)
			buf = buf[size:]
		}
	}
	if e = a.PublishFile(f, mime, fmt.Sprintf("%x", hash.Sum(nil))); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE radio_job SET result=$2,state='completed' WHERE id=$1", id, x.ID); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_notice(member,app,event,subject) VALUES($1,'music','radio-recording',$2) ON CONFLICT DO NOTHING", owner, id); e != nil {
		return e
	}
	return tx.Commit()
}
