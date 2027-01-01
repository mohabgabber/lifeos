package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDirectMediaLinks(t *testing.T) {
	for _, raw := range []string{
		"http://media.example/title.mp4", "https://user:pw@media.example/title.mp4",
		"https://127.0.0.1/", "https://10.10.0.1/", "https://169.254.169.254/",
		"https://[::ffff:192.168.0.1]/", "https://localhost/a", "https://loop.localhost/a",
		"https://media.example:8000/", "file:///tmp/x", "https://media.example/a#private",
	} {
		if _, err := directMediaJob("cinema", youtubeInput{URL: raw}); err == nil {
			t.Errorf("accepted invalid source %s", raw)
		}
	}
	raw := "https://media.example/files/Studio%20session.mp4?ticket=hidden"
	j, err := directMediaJob("cinema", youtubeInput{URL: raw})
	if err != nil || !j.Direct || j.Source != raw || j.Title != "Studio session" || j.Playlist || len(j.IDs) != 1 {
		t.Fatal("direct media metadata", err)
	}
	if _, err = directMediaJob("music", youtubeInput{URL: raw, Title: strings.Repeat("x", 201)}); err == nil {
		t.Fatal("oversized title accepted")
	}
}

func directFixture(app string) []byte {
	b := make([]byte, appChunk+319)
	if app == "cinema" {
		copy(b, "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42")
	} else {
		copy(b, []byte{0xff, 0xfb, 0x90, 0})
	}
	return b
}
func directResponse(b []byte) *http.Response {
	return &http.Response{StatusCode: 200, ContentLength: int64(len(b)), Header: http.Header{"Content-Type": {"application/octet-stream"}}, Body: io.NopCloser(bytes.NewReader(b))}
}
func TestDirectMediaBoundaries(t *testing.T) {
	for _, app := range []string{"cinema", "music"} {
		b := directFixture(app)
		for _, k := range []string{"ok", "chunked", "oversize", "unknown oversize", "short", "encoded", "partial", "page", "playlist"} {
			res := directResponse(b)
			limit := int64(len(b))
			switch k {
			case "chunked":
				res.ContentLength = -1
			case "oversize":
				limit--
			case "unknown oversize":
				limit--
				res.ContentLength = -1
			case "short":
				res.ContentLength++
				limit++
			case "encoded":
				res.Header.Set("Content-Encoding", "gzip")
			case "partial":
				res.StatusCode = 206
			case "page":
				res = directResponse([]byte("<html>Sign in</html>"))
			case "playlist":
				res.Header.Set("Content-Type", "application/vnd.apple.mpegurl")
			}
			var received int64
			size, err := readDirectMedia(app, res, limit, func(p []byte, off int64) error {
				if off != received || off+int64(len(p)) > limit {
					t.Fatal("unbounded part")
				}
				received += int64(len(p))
				return nil
			})
			if k == "ok" || k == "chunked" {
				if err != nil || size != limit || received != limit {
					t.Fatal(app, k, err)
				}
			} else if err == nil {
				t.Error("accepted invalid", app, k)
			}
		}
	}
}

// Exercise the real database and encrypted library path without external I/O.
func TestDirectMediaPublishing(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	t.Setenv("LIFEOS_YOUTUBE_WORKER", "")
	db := financeTestDatabase(t)
	s := server{db: db}
	ctx := context.Background()
	for _, which := range []string{"music", "cinema", "personal"} {
		app, hidden := which, which == "personal"
		if hidden {
			app = "cinema"
		}
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		a, e := backgroundMediaAccess(ctx, tx, "one", app)
		if e != nil {
			t.Fatal(e)
		}
		out, e := manageScopedImports(a, youtubeInput{Op: "direct", URL: "https://media.example/file?secret=private", Title: "Personal recording"}, hidden)
		if e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(); e != nil {
			t.Fatal(e)
		}
		task := youtubeTask{id: out.(fields)["id"].(string), app: app, owner: "one", lease: randomID(), concealed: hidden}
		if hidden {
			check, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer check.Rollback()
			a.tx = check
			for _, scope := range []bool{true, false} {
				result, err := manageScopedImports(a, youtubeInput{Op: "list"}, scope)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, row := range result.(fields)["jobs"].([]fields) {
					if row["id"] == task.id {
						found = true
					}
				}
				if found != scope {
					t.Fatal("job crossed library boundary")
				}
			}
			if _, err = manageYoutube(a, youtubeInput{Op: "cancel", ID: task.id}); err != missing {
				t.Fatal("public command on private import", err)
			}
			if _, err = manageScopedImports(a, youtubeInput{Op: "add"}, true); err != forbidden {
				t.Fatal("hidden YouTube import", err)
			}
			check.Rollback()
		}
		var payload []byte
		e = db.QueryRow("UPDATE media_imports SET state='running',lease=$2 WHERE id=$1 RETURNING payload", task.id, task.lease).Scan(&payload)
		if e != nil || task.open(payload) != nil || !task.job.Direct || bytes.Contains(payload, []byte("secret")) {
			t.Fatal("queue", e)
		}
		fetch := func(_ context.Context, origin podcastOrigin, headers http.Header, read func(*http.Response) error) error {
			if origin.URL != task.job.Source || headers.Get("Authorization") != "" {
				t.Fatal("source or credentials")
			}
			return read(directResponse(directFixture(app)))
		}
		if e = s.processDirect(ctx, &task, 2<<20, fetch); e != nil {
			t.Fatal(app, e)
		}
		var state string
		e = db.QueryRow("SELECT state,payload FROM media_imports WHERE id=$1", task.id).Scan(&state, &payload)
		if e != nil || task.open(payload) != nil || state != "complete" || task.job.Source != "" || task.job.Items[0] == "" || task.job.Bytes != appChunk+319 {
			t.Fatal("publication", e, state)
		}
		var ok bool
		q := "SELECT EXISTS(SELECT 1 FROM cinema_objects WHERE id=$1 AND owner='one' AND state='ready' AND purpose='video')"
		if app == "music" {
			q = "SELECT EXISTS(SELECT 1 FROM lifeos_item WHERE id=$1 AND owner='one' AND kind='track' AND app='music')"
		}
		if hidden {
			q = "SELECT EXISTS(SELECT 1 FROM cinema_objects WHERE id=$1 AND owner='one' AND state='ready' AND purpose='video' AND concealed)"
			if e = db.QueryRow("SELECT EXISTS(SELECT 1 FROM lifeos_notice WHERE subject=$1)", task.id).Scan(&ok); e != nil || ok {
				t.Fatal("private notification", e)
			}
		}
		if e = db.QueryRow(q, task.job.Items[0]).Scan(&ok); e != nil || !ok {
			t.Fatal("missing media", e)
		}
	}
}

func TestDirectBatchHidden(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a, err := backgroundMediaAccess(ctx, tx, "one", "cinema")
	if err != nil {
		t.Fatal(err)
	}
	urls := []string{"https://example.org/first.mp4?signature=private", "http://example.org/bad", "https://example.org/second.mp4"}
	out, err := manageScopedImports(a, youtubeInput{Op: "direct", URLs: append(urls, urls[0])}, true)
	if err != nil {
		t.Fatal(err)
	}
	batch := out.(fields)
	failed := batch["rejected"].([]int)
	if batch["accepted"] != 2 || len(failed) != 1 || failed[0] != 1 {
		t.Fatal(batch)
	}
	for _, hidden := range []bool{false, true} {
		result, err := manageScopedImports(a, youtubeInput{Op: "list"}, hidden)
		if err != nil {
			t.Fatal(err)
		}
		jobs := result.(fields)["jobs"].([]fields)
		if hidden && len(jobs) != 2 || !hidden && len(jobs) != 0 {
			t.Fatal("incorrect scope")
		}
	}
	if _, err = manageScopedImports(a, youtubeInput{Op: "direct", URLs: make([]string, 101)}, true); err == nil {
		t.Fatal("missing batch bound")
	}
}

func TestDirectParallelClaims(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a, err := backgroundMediaAccess(ctx, tx, "one", "cinema")
	if err != nil {
		t.Fatal(err)
	}
	_, err = manageScopedImports(a, youtubeInput{Op: "direct", URLs: []string{
		"https://example.org/first.mp4", "https://example.org/second.mp4",
		"https://example.org/third.mp4", "https://example.org/fourth.mp4",
	}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	started := make(chan youtubeTask, 4)
	stop := make(chan struct{})
	go func() {
		defer close(stop)
		s.mediaWorkers(ctx, func(c context.Context, job youtubeTask) {
			started <- job
			<-c.Done()
		})
	}()
	defer func() { cancel(); <-stop }()
	claimed := map[string]bool{}
	for len(claimed) < 3 {
		select {
		case job := <-started:
			if !job.concealed || !job.job.Direct || claimed[job.id] {
				t.Fatal("invalid concurrent claim")
			}
			claimed[job.id] = true
		case <-ctx.Done():
			t.Fatal("direct downloads ran serially")
		}
	}
	var queued int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM media_imports WHERE owner='one' AND state='queued' AND concealed AND direct").Scan(&queued); err != nil || queued != 1 {
		t.Fatal("expected one waiting job", queued, err)
	}
}
