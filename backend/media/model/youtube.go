package model

import (
	"database/sql"
	"encoding/json"
	"errors"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type YoutubeInput struct {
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

type YoutubeTask struct {
	Id, App, Owner, Lease string     `json:"-"`
	Job                   youtubeJob `json:"-"`
	Concealed             bool       `json:"-"`
}

var VideoID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

var playlistID = regexp.MustCompile(`^[a-zA-Z0-9_-]{10,100}$`)

func YoutubeReady() bool {
	u, e := url.Parse(os.Getenv("LIFEOS_YOUTUBE_WORKER"))
	if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || len(os.Getenv("LIFEOS_YOUTUBE_KEY")) != 64 {
		return false
	}
	return u.Host == "youtube-import:8091" || net.ParseIP(u.Hostname()).IsLoopback()
}

// Only the identifier crosses the worker boundary. Discard tracking parameters,
// timestamps and all user-supplied origins before queueing anything.
func YoutubeLink(raw string) (youtubeJob, error) {
	var j youtubeJob
	invalid := platform.Bad("Enter a YouTube video or playlist link")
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
	if path != "playlist" && !VideoID.MatchString(id) {
		return j, invalid
	}
	if list := query.Get("list"); list != "" {
		if !playlistID.MatchString(list) {
			return j, invalid
		}
		return youtubeJob{Source: list, Playlist: true, Title: "YouTube playlist"}, nil
	}
	if !VideoID.MatchString(id) {
		return j, invalid
	}
	return youtubeJob{Source: id, IDs: []string{id}, Items: []string{""}, Title: "YouTube video"}, nil
}

func (t YoutubeTask) Seal() ([]byte, error) {
	raw, e := json.Marshal(t.Job)
	if e != nil {
		return nil, e
	}
	return t.Crypt("youtube/"+t.Id, raw, true)
}

func (t *YoutubeTask) Open(raw []byte) error {
	data, e := t.Crypt("youtube/"+t.Id, raw, false)
	if e != nil {
		return e
	}
	return json.Unmarshal(data, &t.Job)
}

func (t YoutubeTask) Crypt(key string, data []byte, seal bool) ([]byte, error) {
	if t.Concealed {
		if t.App != "cinema" {
			return nil, platform.Forbidden
		}
		return cinemamodel.CinemaCrypt(t.Owner, true, "import/"+key, data, seal)
	}
	return platform.AppSeal(t.App, t.Owner, key, data, seal)
}

func ManageYoutube(a platform.AppRequest, in YoutubeInput) (any, error) {
	return ManageScopedImports(a, in, false)
}

func ManageScopedImports(a platform.AppRequest, in YoutubeInput, hidden bool) (any, error) {
	if a.Restricted || hidden && (a.App != "cinema" || in.Op == "add") {
		return nil, platform.Forbidden
	}
	if in.Op == "list" {
		rows, e := a.Tx.QueryContext(a.Ctx, `SELECT id,state,payload FROM media_imports WHERE owner=$1 AND app=$2 AND concealed=$3 ORDER BY state IN ('running','queued') DESC,created DESC LIMIT 120`, a.ID, a.App, hidden)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		jobs := []platform.Fields{}
		for rows.Next() {
			t := YoutubeTask{App: a.App, Owner: a.ID, Concealed: hidden}
			var state string
			var data []byte
			if e = rows.Scan(&t.Id, &state, &data); e != nil {
				return nil, e
			}
			if e = t.Open(data); e != nil {
				return nil, e
			}
			j := &t.Job
			count := 0
			for _, item := range j.Items {
				if item != "" {
					count++
				}
			}
			jobs = append(jobs, platform.Fields{"id": t.Id, "status": state, "title": j.Title, "direct": j.Direct, "bytes": j.Bytes, "totalBytes": j.TotalBytes, "rate": j.Rate, "playlist": j.Playlist, "total": len(j.IDs), "done": count, "failed": j.Failed, "skipped": j.Skipped, "error": j.Error})
		}
		return platform.Fields{"jobs": jobs, "enabled": !hidden && YoutubeReady()}, rows.Err()
	}
	t := YoutubeTask{Id: in.ID, App: a.App, Owner: a.ID, Concealed: hidden}
	if in.Op == "add" || in.Op == "direct" || in.Op == "retry" {
		if in.Op == "add" && !YoutubeReady() {
			return nil, platform.Problem{Code: 503, Text: "YouTube imports are unavailable"}
		}
		if _, e := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,6199))", a.ID); e != nil {
			return nil, e
		}
		var n int
		if e := a.Tx.QueryRowContext(a.Ctx, "SELECT count(*) FROM media_imports WHERE owner=$1 AND state IN ('queued','running')", a.ID).Scan(&n); e != nil {
			return nil, e
		}
		if in.Op == "direct" && in.URLs != nil {
			return queueDirectBatch(a, t, in.URLs, n)
		}
		if n >= 10 && (in.Op == "add" || n >= directQueueLimit) {
			return nil, platform.Bad("Wait for a current import to finish")
		}
	}
	if in.Op == "add" || in.Op == "direct" {
		var j youtubeJob
		var e error
		if in.Op == "direct" {
			j, e = DirectMediaJob(a.App, in)
		} else {
			j, e = YoutubeLink(in.URL)
		}
		if e != nil {
			return nil, e
		}
		if e = pruneImports(a, hidden); e != nil {
			return nil, e
		}
		id, e := enqueueImport(a, t, j)
		return platform.Fields{"id": id}, e
	}
	var state string
	var raw []byte
	e := a.Tx.QueryRowContext(a.Ctx, "SELECT state,payload FROM media_imports WHERE id=$1 AND owner=$2 AND app=$3 AND concealed=$4 FOR UPDATE", t.Id, t.Owner, t.App, hidden).Scan(&state, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, platform.Missing
	}
	if e != nil {
		return nil, e
	}
	active := state == "queued" || state == "running"
	switch {
	case in.Op == "dismiss" && !active:
		_, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM media_imports WHERE id=$1", t.Id)
	case in.Op == "cancel" && active:
		_, e = a.Tx.ExecContext(a.Ctx, "UPDATE media_imports SET state='cancelled',lease='' WHERE id=$1", t.Id)
	case in.Op == "retry" && !active && state != "complete":
		if e = t.Open(raw); e != nil {
			return nil, e
		}
		if !t.Job.Direct && !YoutubeReady() {
			return nil, platform.Problem{Code: 503, Text: "YouTube imports are unavailable"}
		}
		t.Job.Bytes, t.Job.TotalBytes, t.Job.Rate = 0, 0, 0
		t.Job.Next = 0
		t.Job.Failed = 0
		t.Job.Error = ""
		t.Job.Retried = false
		if raw, e = t.Seal(); e != nil {
			return nil, e
		}
		_, e = a.Tx.ExecContext(a.Ctx, "UPDATE media_imports SET payload=$2,state='queued',lease='',available=now() WHERE id=$1", t.Id, raw)
	default:
		return nil, platform.Bad("This import has changed. Refresh the list.")
	}
	return platform.Done, e
}

func pruneImports(a platform.AppRequest, hidden bool) error {
	_, err := a.Tx.ExecContext(a.Ctx, `DELETE FROM media_imports WHERE id IN (SELECT id FROM media_imports WHERE owner=$1 AND app=$2 AND concealed=$3 AND state NOT IN ('queued','running') ORDER BY created DESC OFFSET 100)`, a.ID, a.App, hidden)
	return err
}

func enqueueImport(a platform.AppRequest, t YoutubeTask, j youtubeJob) (string, error) {
	t.Id = platform.RandomID()
	t.Job = j
	raw, err := t.Seal()
	if err != nil {
		return "", err
	}
	_, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO media_imports(id,owner,app,payload,state,concealed,direct) VALUES($1,$2,$3,$4,'queued',$5,$6)", t.Id, t.Owner, t.App, raw, t.Concealed, j.Direct)
	return t.Id, err
}
