package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

func radioJobs(a appRequest) (any, error) {
	rows, e := a.tx.QueryContext(a.ctx, "SELECT j.id,j.station,j.kind,j.due,j.minutes,j.state,j.bytes,j.result,i.payload FROM radio_job j JOIN lifeos_item i ON i.app='music' AND i.id=j.station AND i.owner=j.owner AND i.kind='station' WHERE j.owner=$1 ORDER BY j.due DESC LIMIT 150", a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	jobs := []fields{}
	for rows.Next() {
		var id, station, kind, state, result string
		var at time.Time
		var minutes int
		var size int64
		var sealed []byte
		if e = rows.Scan(&id, &station, &kind, &at, &minutes, &state, &size, &result, &sealed); e != nil {
			return nil, e
		}
		if radioJobExcluded(a.ID, station, sealed) {
			continue
		}
		jobs = append(jobs, fields{"id": id, "station": station, "kind": kind, "at": at.UnixMilli(), "minutes": minutes, "state": state, "bytes": size, "result": result})
	}
	return fields{"jobs": jobs}, rows.Err()
}

const allowedRadio = ` FROM radio_job j JOIN lifeos_item i ON i.id=j.station AND i.app='music' AND i.owner=j.owner AND i.kind='station'
 JOIN members m ON m.id=j.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=j.owner
 LEFT JOIN lifeos_app_policy p ON p.app='music' AND p.member=j.owner
 WHERE NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true)) `

func radioJobExcluded(owner, id string, sealed []byte) bool {
	data, e := appSeal("music", owner, "item/"+id+"/station", sealed, false)
	return e != nil || unavailableStation(appItem{Kind: "station", Data: data})
}

// Filter previously scheduled jobs before creating notices or opening streams.
// Keep existing station records and completed audio.
func (s *server) filterDueRadio(ctx context.Context, cutoff time.Time) error {
	rows, e := s.db.QueryContext(ctx, "SELECT j.id,j.owner,j.station,i.payload"+allowedRadio+"AND j.state='scheduled' AND j.due<=$1", cutoff)
	if e != nil {
		return e
	}
	defer rows.Close()
	var cancel []string
	for rows.Next() {
		var id, owner, station string
		var sealed []byte
		if e = rows.Scan(&id, &owner, &station, &sealed); e != nil {
			return e
		}
		if radioJobExcluded(owner, station, sealed) {
			cancel = append(cancel, id)
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if len(cancel) > 0 {
		_, e = s.db.ExecContext(ctx, "UPDATE radio_job SET state='cancelled' WHERE id=ANY($1) AND state='scheduled'", cancel)
	}
	return e
}

func (s *server) radioWorker(ctx context.Context) {
	ticker := time.NewTicker(12 * time.Second)
	defer ticker.Stop()
	slots := make(chan struct{}, 3)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		liveTitles.Range(func(k, v any) bool {
			if time.Since(v.(onAir).at) > 10*time.Minute {
				liveTitles.Delete(k)
			}
			return true
		})
		_, _ = s.db.ExecContext(ctx, `UPDATE radio_job SET state='failed' WHERE state='recording' AND touched<now()-interval '2 minutes' OR state='scheduled' AND due<now()-interval '3 minutes'`)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM radio_part WHERE job IN(SELECT id FROM radio_job WHERE state<>'recording')`)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM radio_job WHERE due<now()-interval '60 days' AND state NOT IN ('scheduled','recording')`)
		cutoff := time.Now()
		if s.filterDueRadio(ctx, cutoff) != nil {
			continue
		}
		_, _ = s.db.ExecContext(ctx, `WITH fired AS (UPDATE radio_job SET state='ringing' WHERE id IN (SELECT j.id`+allowedRadio+`AND j.due<=$1 AND j.kind='alarm' AND j.state='scheduled') RETURNING owner,id)
 INSERT INTO lifeos_notice(member,app,event,subject) SELECT owner,'music','radio-alarm',id FROM fired ON CONFLICT DO NOTHING`, cutoff)
		for len(slots) < cap(slots) {
			var id string
			if e := s.db.QueryRowContext(ctx, `UPDATE radio_job SET state='recording',touched=now() WHERE id=(SELECT j.id`+allowedRadio+`AND j.kind='record' AND j.state='scheduled' AND j.due<=$1 ORDER BY due LIMIT 1 FOR UPDATE OF j SKIP LOCKED) RETURNING id`, cutoff).Scan(&id); e != nil {
				break
			}
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				if s.captureRadio(ctx, id) != nil {
					_, _ = s.db.ExecContext(ctx, "UPDATE radio_job SET state='failed' WHERE id=$1 AND state='recording'", id)
				}
			}()
		}
	}
}
func (s *server) captureRadio(ctx context.Context, id string) error {
	var owner, station string
	var minutes, quota int
	if err := s.db.QueryRowContext(ctx, "SELECT j.owner,j.station,j.minutes,coalesce(p.quota_mb,2048)"+allowedRadio+"AND j.id=$1 AND j.state='recording'", id).Scan(&owner, &station, &minutes, &quota); err != nil {
		return err
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "music", Quota: quota}}
	_, origin, e := podcastAddress(a, station)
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
		err := podcastRead(timer, origin, http.Header{"Accept": {"audio/*"}}, func(res *http.Response) error {
			if e := tuneRadio(res, station); e != nil {
				return e
			}
			chunk := make([]byte, appChunk)
			for {
				n, rerr := io.ReadAtLeast(res.Body, chunk, 32<<10)
				if n > 0 {
					if total+int64(n) > int64(quota)<<20 {
						return forbidden
					}
					if len(header) < 262144 {
						header = append(header, chunk[:min(n, 262144-len(header))]...)
					}
					b, e := appSeal("music", owner, fileAAD(id, int64(count)), chunk[:n], true)
					if e != nil {
						return e
					}
					result, e := s.db.ExecContext(ctx, `WITH active AS (UPDATE radio_job SET touched=now(),bytes=bytes+$2 WHERE id IN (SELECT j.id`+allowedRadio+`AND j.id=$1 AND j.state='recording') RETURNING id) INSERT INTO radio_part(job,part,sealed) SELECT id,$3,$4 FROM active`, id, n, count, b)
					if e != nil {
						return e
					}
					if wrote, _ := result.RowsAffected(); wrote != 1 {
						return forbidden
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
		if errors.Is(err, forbidden) {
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
	tags, mime := inspectAudio(header, total)
	if mime == "" {
		return errors.New("unsupported audio")
	}
	tx, e = s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a.tx = tx
	if e = tx.QueryRowContext(ctx, "SELECT coalesce(p.quota_mb,2048)"+allowedRadio+"AND j.id=$1 AND j.state='recording' FOR UPDATE OF j", id).Scan(&a.Quota); e != nil {
		return e
	}
	src, e := a.get(station, false)
	if e != nil {
		return e
	}
	var m recording
	if e = json.Unmarshal(src.Data, &m); e != nil {
		return e
	}
	tags.Title = m.Title + " · " + time.Now().UTC().Format("02 Jan 15:04 UTC")
	tags.Artist = m.Title
	tags.Album = "Radio recordings"
	x, e := a.personal("track", id)
	if e != nil {
		return e
	}
	x, e = a.save(x, recording{musicTags: tags})
	if e != nil {
		return e
	}
	f, e := a.beginFile(x.ID, "original", id, total)
	if e != nil {
		return e
	}
	buf := make([]byte, 0, appChunk*2)
	for i := 0; i < count; i++ {
		var sealed []byte
		if e = tx.QueryRowContext(ctx, "SELECT sealed FROM radio_part WHERE job=$1 AND part=$2", id, i).Scan(&sealed); e != nil {
			return e
		}
		b, e := appSeal("music", owner, fileAAD(id, int64(i)), sealed, false)
		if e != nil {
			return e
		}
		buf = append(buf, b...)
		for len(buf) >= int(appChunk) || i == count-1 && len(buf) > 0 {
			size := min(len(buf), int(appChunk))
			if e = a.writeFile(f, buf[:size]); e != nil {
				return e
			}
			f.Received += int64(size)
			buf = buf[size:]
		}
	}
	if e = a.publishFile(f, mime, fmt.Sprintf("%x", hash.Sum(nil))); e != nil {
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
