package model

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"
)

// Each direct download holds one database connection for encrypted staging.
// Leave the rest of the pool available for requests, leases and publication.
const directWorkers = 3

func MediaWorkers(s *platform.Server, ctx context.Context, run func(context.Context, YoutubeTask)) {
	var wg sync.WaitGroup
	for i := 0; i < directWorkers; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); mediaWorker(s, ctx, true, run) }()
	}
	mediaWorker(s, ctx, false, run)
	wg.Wait()
}

// Each lane claims a distinct job. Jobs created before the direct flag was
// introduced still drain through the original lane, using the sealed job type.
func mediaWorker(s *platform.Server, ctx context.Context, direct bool, run func(context.Context, YoutubeTask)) {
	for ctx.Err() == nil {
		var t YoutubeTask
		var data []byte
		t.Lease = platform.RandomID()
		e := s.Db.QueryRowContext(ctx, `UPDATE media_imports SET state='running',lease=$1,available=now()+interval '45 seconds'
  WHERE id=(SELECT id FROM media_imports WHERE state IN ('queued','running') AND available<=now() AND direct=$2
   ORDER BY available,id FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING id,owner,app,payload,concealed`, t.Lease, direct).Scan(&t.Id, &t.Owner, &t.App, &data, &t.Concealed)
		if e != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			continue
		}
		if t.Open(data) != nil || (direct || t.Concealed) && !t.Job.Direct {
			_, _ = s.Db.ExecContext(ctx, `UPDATE media_imports SET state='failed',lease='' WHERE id=$1 AND lease=$2`, t.Id, t.Lease)
			continue
		}
		if !t.Job.Direct && !YoutubeReady() {
			_, _ = s.Db.ExecContext(ctx, "UPDATE media_imports SET state='queued',lease='',available=now()+interval '5 minutes' WHERE id=$1 AND lease=$2", t.Id, t.Lease)
			continue
		}
		run(ctx, t)
	}
}

func (j *youtubeJob) Advance() {
	for j.Next < len(j.Items) && j.Items[j.Next] != "" {
		j.Next++
	}
}

func (j youtubeJob) State() string {
	if j.Next < len(j.IDs) {
		return "queued"
	}
	if j.Failed > 0 {
		return "partial"
	}
	return "complete"
}

func (t YoutubeTask) Access(ctx context.Context, tx *sql.Tx) (platform.AppRequest, error) {
	return BackgroundMediaAccess(ctx, tx, t.Owner, t.App)
}

func BackgroundMediaAccess(ctx context.Context, tx *sql.Tx, owner, app string) (platform.AppRequest, error) {
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: app}}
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
		return a, platform.Forbidden
	}
	if app == "cinema" && a.Role == "owner" {
		a.Quota = 0
	}
	return a, nil
}

type YoutubeError string

func (e YoutubeError) Error() string { return string(e) }

type YoutubeMeta struct {
	Title, Artist               string
	Duration                    float64
	Direct, Explicit, Concealed bool `json:"-"`
}

func FetchYoutube(ctx context.Context, mode, id string, limit int64) (*http.Response, error) {
	if !YoutubeReady() {
		return nil, YoutubeError("worker")
	}
	raw, e := json.Marshal(platform.Fields{"id": id, "mode": mode, "limit": limit})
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
			return nil, YoutubeError(f.Error)
		}
		return nil, YoutubeError("worker")
	}
	return res, nil
}

func (t *YoutubeTask) Publish(ctx context.Context, tx *sql.Tx) error {
	j := &t.Job
	data, e := t.Seal()
	if e != nil {
		return e
	}
	result, e := tx.ExecContext(ctx, `UPDATE media_imports SET payload=$3,state=$4,lease='',available=clock_timestamp() WHERE id=$1 AND lease=$2 AND state='running'`, t.Id, t.Lease, data, j.State())
	if e != nil {
		return e
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return context.Canceled
	}
	return tx.Commit()
}
