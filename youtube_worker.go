package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Each direct download holds one database connection for encrypted staging.
// Leave the rest of the pool available for requests, leases and publication.
const directWorkers = 3

func (s *server) youtubeWorker(ctx context.Context) {
	s.mediaWorkers(ctx, s.runYoutube)
}

func (s *server) mediaWorkers(ctx context.Context, run func(context.Context, youtubeTask)) {
	var wg sync.WaitGroup
	for i := 0; i < directWorkers; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.mediaWorker(ctx, true, run) }()
	}
	s.mediaWorker(ctx, false, run)
	wg.Wait()
}

// Each lane claims a distinct job. Jobs created before the direct flag was
// introduced still drain through the original lane, using the sealed job type.
func (s *server) mediaWorker(ctx context.Context, direct bool, run func(context.Context, youtubeTask)) {
	for ctx.Err() == nil {
		var t youtubeTask
		var data []byte
		t.lease = randomID()
		e := s.db.QueryRowContext(ctx, `UPDATE media_imports SET state='running',lease=$1,available=now()+interval '45 seconds'
  WHERE id=(SELECT id FROM media_imports WHERE state IN ('queued','running') AND available<=now() AND direct=$2
   ORDER BY available,id FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING id,owner,app,payload,concealed`, t.lease, direct).Scan(&t.id, &t.owner, &t.app, &data, &t.concealed)
		if e != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			continue
		}
		if t.open(data) != nil || (direct || t.concealed) && !t.job.Direct {
			_, _ = s.db.ExecContext(ctx, `UPDATE media_imports SET state='failed',lease='' WHERE id=$1 AND lease=$2`, t.id, t.lease)
			continue
		}
		if !t.job.Direct && !youtubeReady() {
			_, _ = s.db.ExecContext(ctx, "UPDATE media_imports SET state='queued',lease='',available=now()+interval '5 minutes' WHERE id=$1 AND lease=$2", t.id, t.lease)
			continue
		}
		run(ctx, t)
	}
}

func (s *server) runYoutube(parent context.Context, t youtubeTask) {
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
				r, e := s.db.ExecContext(ctx, `UPDATE media_imports SET available=now()+interval '45 seconds' WHERE id=$1 AND lease=$2 AND state='running'`, t.id, t.lease)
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
	j := &t.job
	j.advance()
	attempt := t
	attempt.job.Items = slices.Clone(j.Items)
	e := s.processYoutube(ctx, &attempt)
	if e == nil || parent.Err() != nil {
		return
	}
	var p problem
	var reason youtubeError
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
			j.advance()
			state = j.state()
		}
	case errors.As(e, &p) && p.code == 413:
		j.Error = "quota"
	case errors.As(e, &p) && p.code == 403:
		j.Error = "access"
	case errors.Is(e, context.DeadlineExceeded):
		j.Error = "timeout"
	default:
		j.Error = "worker"
	}
	data, err := t.seal()
	if err != nil {
		return
	}
	_, _ = s.db.ExecContext(parent, `UPDATE media_imports SET payload=$3,state=$4,lease='',available=clock_timestamp()+$5::int * interval '1 second' WHERE id=$1 AND lease=$2`, t.id, t.lease, data, state, delay)
}
func (j *youtubeJob) advance() {
	for j.Next < len(j.Items) && j.Items[j.Next] != "" {
		j.Next++
	}
}
func (j youtubeJob) state() string {
	if j.Next < len(j.IDs) {
		return "queued"
	}
	if j.Failed > 0 {
		return "partial"
	}
	return "complete"
}

func (t youtubeTask) access(ctx context.Context, tx *sql.Tx) (appRequest, error) {
	return backgroundMediaAccess(ctx, tx, t.owner, t.app)
}

func backgroundMediaAccess(ctx context.Context, tx *sql.Tx, owner, app string) (appRequest, error) {
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: app}}
	var active, allowed bool
	var age int
	e := tx.QueryRowContext(ctx, `SELECT m.active,m.role,coalesce(l.restricted,false),
 CASE WHEN $2='music' THEN coalesce(p.enabled,true) ELSE coalesce(c.enabled,true) END,
 CASE WHEN $2='music' THEN coalesce(p.quota_mb,2048) ELSE CASE WHEN c.unlimited THEN 0 ELSE coalesce(c.quota_mb,0) END END,coalesce(c.max_age,18)
 FROM members m LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='music'
 LEFT JOIN cinema_access c ON c.member=m.id WHERE m.id=$1`, owner, app).Scan(&active, &a.Role, &a.Restricted, &allowed, &a.Quota, &age)
	if e != nil {
		return a, e
	}
	if !active || a.Restricted || (a.Role != "owner" && (!allowed || app == "cinema" && age < 18)) {
		return a, forbidden
	}
	if app == "cinema" && a.Role == "owner" {
		a.Quota = 0
	}
	return a, nil
}

type youtubeError string

func (e youtubeError) Error() string { return string(e) }

type youtubeMeta struct {
	Title, Artist               string
	Duration                    float64
	direct, explicit, concealed bool
}

func fetchYoutube(ctx context.Context, mode, id string, limit int64) (*http.Response, error) {
	if !youtubeReady() {
		return nil, youtubeError("worker")
	}
	raw, e := json.Marshal(fields{"id": id, "mode": mode, "limit": limit})
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", os.Getenv("LIFEOS_YOUTUBE_WORKER")+"/fetch", bytes.NewReader(raw))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("LIFEOS_YOUTUBE_KEY"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-LifeOS-Import-Errors", "2")
	client := http.Client{Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 16384}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	if res.StatusCode != 200 {
		defer res.Body.Close()
		var f struct{ Error string }
		if res.StatusCode == 422 && json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&f) == nil && slices.Contains([]string{"size", "unavailable", "conversion", "timeout", "restricted", "playlist-size", "verification", "rate-limit", "denied"}, f.Error) {
			return nil, youtubeError(f.Error)
		}
		return nil, youtubeError("worker")
	}
	return res, nil
}

func (s *server) processYoutube(ctx context.Context, t *youtubeTask) error {
	j := &t.job
	if j.Error == "verification" || j.Error == "rate-limit" {
		j.Error = ""
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	a, e := t.access(ctx, tx)
	if e == nil && j.Direct {
		limit, err := directMediaLimit(a)
		tx.Rollback()
		if err != nil {
			return err
		}
		return s.processDirect(ctx, t, limit, podcastRead)
	}
	tx.Rollback()
	if e != nil {
		return e
	}
	var key, item string
	var res *http.Response
	var meta youtubeMeta
	listing := j.Playlist && len(j.IDs) == 0
	if listing {
		response, e := fetchYoutube(ctx, "playlist", j.Source, 0)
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
			return youtubeError("unavailable")
		}
		j.Title = list.Title
		if t.app == "cinema" {
			j.Title = strings.ReplaceAll(j.Title, ",", "，")
		}
		j.Skipped = list.Skipped
		seen := map[string]bool{}
		for _, v := range list.IDs {
			if !videoID.MatchString(v) || seen[v] {
				j.Skipped++
				continue
			}
			j.IDs = append(j.IDs, v)
			seen[v] = true
		}
		if len(j.IDs) == 0 {
			return youtubeError("unavailable")
		}
		j.Items = make([]string, len(j.IDs))
	} else {
		if j.Next >= len(j.IDs) || j.Next >= len(j.Items) {
			return youtubeError("unavailable")
		}
		video := j.IDs[j.Next]
		key, e = appProof(t.app, t.owner, "youtube", video)
		if e != nil {
			return e
		}
		query := `SELECT s.item FROM media_sources s JOIN cinema_objects x ON s.item=x.id AND s.owner=x.owner AND NOT x.concealed AND x.state='ready' AND x.purpose='video'`
		mode, mime, limit := "mp4", "video/mp4", cinemaTransferSize(a.Quota)
		if t.app == "music" {
			mode, mime, limit = "mp3", "audio/mpeg", min(limit, 1<<30)
			query = `SELECT s.item FROM media_sources s JOIN lifeos_item x ON s.item=x.id AND s.owner=x.owner AND s.app=x.app AND x.kind='track'`
		}
		e = s.db.QueryRowContext(ctx, query+" WHERE s.owner=$1 AND s.app=$2 AND s.source=$3", t.owner, t.app, key).Scan(&item)
		if errors.Is(e, sql.ErrNoRows) {
			res, e = fetchYoutube(ctx, mode, video, limit)
			if e != nil {
				return e
			}
			defer res.Body.Close()
			if res.ContentLength < 1 || res.ContentLength > limit || res.Header.Get("Content-Type") != mime {
				return youtubeError("conversion")
			}
			data, e := base64.StdEncoding.DecodeString(res.Header.Get("X-Metadata"))
			if e != nil || json.Unmarshal(data, &meta) != nil || strings.TrimSpace(meta.Title) == "" || len(meta.Title) > 512 || len(meta.Artist) > 512 || meta.Duration < 0 || meta.Duration > 864000 {
				return youtubeError("conversion")
			}
		} else if e != nil {
			return e
		}
	}
	// Publish each recording and its playlist entry together. A cancelled job
	// loses its lease and rolls back the entire in-flight recording.
	tx, e = s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a, e = t.access(ctx, tx)
	if e != nil {
		return e
	}
	if !listing {
		if res != nil {
			if t.app == "music" {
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
			if e = j.addToPlaylist(a, item); e != nil {
				return e
			}
		}
		j.Items[j.Next] = item
		j.advance()
	}
	return t.publish(ctx, tx)
}
func (t *youtubeTask) publish(ctx context.Context, tx *sql.Tx) error {
	j := &t.job
	data, e := t.seal()
	if e != nil {
		return e
	}
	result, e := tx.ExecContext(ctx, `UPDATE media_imports SET payload=$3,state=$4,lease='',available=clock_timestamp() WHERE id=$1 AND lease=$2 AND state='running'`, t.id, t.lease, data, j.state())
	if e != nil {
		return e
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return context.Canceled
	}
	return tx.Commit()
}
