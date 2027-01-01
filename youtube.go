package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type youtubeInput struct {
	Title string   `json:"title"`
	URLs  []string `json:"urls"`
	Op    string   `json:"op"`
	URL   string   `json:"url"`
	ID    string   `json:"id"`
}
type youtubeJob struct {
	Direct, ExplicitTitle bool
	Bytes, TotalBytes     int64
	Rate                  int
	Title                 string
	Source                string
	Playlist              bool
	IDs                   []string
	Items                 []string
	Mix                   string
	Next, Failed, Skipped int
	Error                 string
	Retried               bool
}
type youtubeTask struct {
	id, app, owner, lease string
	job                   youtubeJob
	concealed             bool
}

var videoID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)
var playlistID = regexp.MustCompile(`^[a-zA-Z0-9_-]{10,100}$`)

func youtubeReady() bool {
	u, e := url.Parse(os.Getenv("LIFEOS_YOUTUBE_WORKER"))
	if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || len(os.Getenv("LIFEOS_YOUTUBE_KEY")) != 64 {
		return false
	}
	return u.Host == "youtube-import:8091" || net.ParseIP(u.Hostname()).IsLoopback()
}

// Only the identifier crosses the worker boundary. Discard tracking parameters,
// timestamps and all user-supplied origins before queueing anything.
func youtubeLink(raw string) (youtubeJob, error) {
	var j youtubeJob
	invalid := bad("Enter a YouTube video or playlist link")
	raw = strings.TrimSpace(raw)
	if len(raw) > 4096 {
		return j, invalid
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return j, invalid
	}
	path := strings.Trim(u.Path, "/")
	query := u.Query()
	var id string
	switch strings.ToLower(u.Host) {
	case "youtu.be":
		id = path
	case "youtube.com", "www.youtube.com", "music.youtube.com", "m.youtube.com":
		switch path {
		case "watch":
			id = query.Get("v")
		case "playlist":
			if query.Get("list") == "" {
				return j, invalid
			}
		default:
			kind, rest, ok := strings.Cut(path, "/")
			if !ok || (kind != "shorts" && kind != "embed" && kind != "live") {
				return j, invalid
			}
			id = rest
		}
	default:
		return j, invalid
	}
	if path != "playlist" && !videoID.MatchString(id) {
		return j, invalid
	}
	if list := query.Get("list"); list != "" {
		if !playlistID.MatchString(list) {
			return j, invalid
		}
		return youtubeJob{Source: list, Playlist: true, Title: "YouTube playlist"}, nil
	}
	if !videoID.MatchString(id) {
		return j, invalid
	}
	return youtubeJob{Source: id, IDs: []string{id}, Items: []string{""}, Title: "YouTube video"}, nil
}
func (t youtubeTask) seal() ([]byte, error) {
	raw, e := json.Marshal(t.job)
	if e != nil {
		return nil, e
	}
	return t.crypt("youtube/"+t.id, raw, true)
}
func (t *youtubeTask) open(raw []byte) error {
	data, e := t.crypt("youtube/"+t.id, raw, false)
	if e != nil {
		return e
	}
	return json.Unmarshal(data, &t.job)
}
func (t youtubeTask) crypt(key string, data []byte, seal bool) ([]byte, error) {
	if t.concealed {
		if t.app != "cinema" {
			return nil, forbidden
		}
		return cinemaCrypt(t.owner, true, "import/"+key, data, seal)
	}
	return appSeal(t.app, t.owner, key, data, seal)
}
func manageYoutube(a appRequest, in youtubeInput) (any, error) {
	return manageScopedImports(a, in, false)
}
func manageScopedImports(a appRequest, in youtubeInput, hidden bool) (any, error) {
	if a.Restricted || hidden && (a.App != "cinema" || in.Op == "add") {
		return nil, forbidden
	}
	if in.Op == "list" {
		rows, e := a.tx.QueryContext(a.ctx, `SELECT id,state,payload FROM media_imports WHERE owner=$1 AND app=$2 AND concealed=$3 ORDER BY state IN ('running','queued') DESC,created DESC LIMIT 120`, a.ID, a.App, hidden)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		jobs := []fields{}
		for rows.Next() {
			t := youtubeTask{app: a.App, owner: a.ID, concealed: hidden}
			var state string
			var data []byte
			if e = rows.Scan(&t.id, &state, &data); e != nil {
				return nil, e
			}
			if e = t.open(data); e != nil {
				return nil, e
			}
			j := &t.job
			count := 0
			for _, item := range j.Items {
				if item != "" {
					count++
				}
			}
			jobs = append(jobs, fields{"id": t.id, "status": state, "title": j.Title, "direct": j.Direct, "bytes": j.Bytes, "totalBytes": j.TotalBytes, "rate": j.Rate, "playlist": j.Playlist, "total": len(j.IDs), "done": count, "failed": j.Failed, "skipped": j.Skipped, "error": j.Error})
		}
		return fields{"jobs": jobs, "enabled": !hidden && youtubeReady()}, rows.Err()
	}
	t := youtubeTask{id: in.ID, app: a.App, owner: a.ID, concealed: hidden}
	if in.Op == "add" || in.Op == "direct" || in.Op == "retry" {
		if in.Op == "add" && !youtubeReady() {
			return nil, problem{503, "YouTube imports are unavailable"}
		}
		if _, e := a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,6199))", a.ID); e != nil {
			return nil, e
		}
		var n int
		if e := a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM media_imports WHERE owner=$1 AND state IN ('queued','running')", a.ID).Scan(&n); e != nil {
			return nil, e
		}
		if in.Op == "direct" && in.URLs != nil {
			return queueDirectBatch(a, t, in.URLs, n)
		}
		if n >= 10 && (in.Op == "add" || n >= directQueueLimit) {
			return nil, bad("Wait for a current import to finish")
		}
	}
	if in.Op == "add" || in.Op == "direct" {
		var j youtubeJob
		var e error
		if in.Op == "direct" {
			j, e = directMediaJob(a.App, in)
		} else {
			j, e = youtubeLink(in.URL)
		}
		if e != nil {
			return nil, e
		}
		if e = pruneImports(a, hidden); e != nil {
			return nil, e
		}
		id, e := enqueueImport(a, t, j)
		return fields{"id": id}, e
	}
	var state string
	var raw []byte
	e := a.tx.QueryRowContext(a.ctx, "SELECT state,payload FROM media_imports WHERE id=$1 AND owner=$2 AND app=$3 AND concealed=$4 FOR UPDATE", t.id, t.owner, t.app, hidden).Scan(&state, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, missing
	}
	if e != nil {
		return nil, e
	}
	active := state == "queued" || state == "running"
	switch {
	case in.Op == "dismiss" && !active:
		_, e = a.tx.ExecContext(a.ctx, "DELETE FROM media_imports WHERE id=$1", t.id)
	case in.Op == "cancel" && active:
		_, e = a.tx.ExecContext(a.ctx, "UPDATE media_imports SET state='cancelled',lease='' WHERE id=$1", t.id)
	case in.Op == "retry" && !active && state != "complete":
		if e = t.open(raw); e != nil {
			return nil, e
		}
		if !t.job.Direct && !youtubeReady() {
			return nil, problem{503, "YouTube imports are unavailable"}
		}
		t.job.Bytes, t.job.TotalBytes, t.job.Rate = 0, 0, 0
		t.job.Next = 0
		t.job.Failed = 0
		t.job.Error = ""
		t.job.Retried = false
		if raw, e = t.seal(); e != nil {
			return nil, e
		}
		_, e = a.tx.ExecContext(a.ctx, "UPDATE media_imports SET payload=$2,state='queued',lease='',available=now() WHERE id=$1", t.id, raw)
	default:
		return nil, bad("This import has changed. Refresh the list.")
	}
	return done, e
}

func pruneImports(a appRequest, hidden bool) error {
	_, err := a.tx.ExecContext(a.ctx, `DELETE FROM media_imports WHERE id IN (SELECT id FROM media_imports WHERE owner=$1 AND app=$2 AND concealed=$3 AND state NOT IN ('queued','running') ORDER BY created DESC OFFSET 100)`, a.ID, a.App, hidden)
	return err
}

func enqueueImport(a appRequest, t youtubeTask, j youtubeJob) (string, error) {
	t.id = randomID()
	t.job = j
	raw, err := t.seal()
	if err != nil {
		return "", err
	}
	_, err = a.tx.ExecContext(a.ctx, "INSERT INTO media_imports(id,owner,app,payload,state,concealed,direct) VALUES($1,$2,$3,$4,'queued',$5,$6)", t.id, t.owner, t.app, raw, t.concealed, j.Direct)
	return t.id, err
}
