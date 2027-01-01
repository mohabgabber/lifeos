package media

import (
	"bytes"
	"context"
	"io"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	mediapkg "lifeos/backend/media"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"testing"
	"time"
)

func directFixture(app string) []byte {
	b := make([]byte, platform.AppChunk+319)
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
			size, err := mediamodel.ReadDirectMedia(app, res, limit, func(p []byte, off int64) error {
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
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	t.Setenv("LIFEOS_YOUTUBE_WORKER", "")
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db}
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
		a, e := mediamodel.BackgroundMediaAccess(ctx, tx, "one", app)
		if e != nil {
			t.Fatal(e)
		}
		out, e := mediamodel.ManageScopedImports(a, mediamodel.YoutubeInput{Op: "direct", URL: "https://media.example/file?secret=private", Title: "Personal recording"}, hidden)
		if e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(); e != nil {
			t.Fatal(e)
		}
		task := mediamodel.YoutubeTask{Id: out.(platform.Fields)["id"].(string), App: app, Owner: "one", Lease: platform.RandomID(), Concealed: hidden}
		if hidden {
			check, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer check.Rollback()
			a.Tx = check
			for _, scope := range []bool{true, false} {
				result, err := mediamodel.ManageScopedImports(a, mediamodel.YoutubeInput{Op: "list"}, scope)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, row := range result.(platform.Fields)["jobs"].([]platform.Fields) {
					if row["id"] == task.Id {
						found = true
					}
				}
				if found != scope {
					t.Fatal("job crossed library boundary")
				}
			}
			if _, err = mediamodel.ManageYoutube(a, mediamodel.YoutubeInput{Op: "cancel", ID: task.Id}); err != platform.Missing {
				t.Fatal("public command on private import", err)
			}
			if _, err = mediamodel.ManageScopedImports(a, mediamodel.YoutubeInput{Op: "add"}, true); err != platform.Forbidden {
				t.Fatal("hidden YouTube import", err)
			}
			check.Rollback()
		}
		var payload []byte
		e = db.QueryRow("UPDATE media_imports SET state='running',lease=$2 WHERE id=$1 RETURNING payload", task.Id, task.Lease).Scan(&payload)
		if e != nil || task.Open(payload) != nil || !task.Job.Direct || bytes.Contains(payload, []byte("secret")) {
			t.Fatal("queue", e)
		}
		fetch := func(_ context.Context, origin musicmodel.PodcastOrigin, headers http.Header, read func(*http.Response) error) error {
			if origin.URL != task.Job.Source || headers.Get("Authorization") != "" {
				t.Fatal("source or credentials")
			}
			return read(directResponse(directFixture(app)))
		}
		if e = mediapkg.ProcessDirect(&s, ctx, &task, 2<<20, fetch); e != nil {
			t.Fatal(app, e)
		}
		var state string
		e = db.QueryRow("SELECT state,payload FROM media_imports WHERE id=$1", task.Id).Scan(&state, &payload)
		if e != nil || task.Open(payload) != nil || state != "complete" || task.Job.Source != "" || task.Job.Items[0] == "" || task.Job.Bytes != platform.AppChunk+319 {
			t.Fatal("publication", e, state)
		}
		var ok bool
		q := "SELECT EXISTS(SELECT 1 FROM cinema_objects WHERE id=$1 AND owner='one' AND state='ready' AND purpose='video')"
		if app == "music" {
			q = "SELECT EXISTS(SELECT 1 FROM lifeos_item WHERE id=$1 AND owner='one' AND kind='track' AND app='music')"
		}
		if hidden {
			q = "SELECT EXISTS(SELECT 1 FROM cinema_objects WHERE id=$1 AND owner='one' AND state='ready' AND purpose='video' AND concealed)"
			if e = db.QueryRow("SELECT EXISTS(SELECT 1 FROM lifeos_notice WHERE subject=$1)", task.Id).Scan(&ok); e != nil || ok {
				t.Fatal("private notification", e)
			}
		}
		if e = db.QueryRow(q, task.Job.Items[0]).Scan(&ok); e != nil || !ok {
			t.Fatal("missing media", e)
		}
	}
}

func TestDirectBatchHidden(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a, err := mediamodel.BackgroundMediaAccess(ctx, tx, "one", "cinema")
	if err != nil {
		t.Fatal(err)
	}
	urls := []string{"https://example.org/first.mp4?signature=private", "http://example.org/bad", "https://example.org/second.mp4"}
	out, err := mediamodel.ManageScopedImports(a, mediamodel.YoutubeInput{Op: "direct", URLs: append(urls, urls[0])}, true)
	if err != nil {
		t.Fatal(err)
	}
	batch := out.(platform.Fields)
	failed := batch["rejected"].([]int)
	if batch["accepted"] != 2 || len(failed) != 1 || failed[0] != 1 {
		t.Fatal(batch)
	}
	for _, hidden := range []bool{false, true} {
		result, err := mediamodel.ManageScopedImports(a, mediamodel.YoutubeInput{Op: "list"}, hidden)
		if err != nil {
			t.Fatal(err)
		}
		jobs := result.(platform.Fields)["jobs"].([]platform.Fields)
		if hidden && len(jobs) != 2 || !hidden && len(jobs) != 0 {
			t.Fatal("incorrect scope")
		}
	}
	if _, err = mediamodel.ManageScopedImports(a, mediamodel.YoutubeInput{Op: "direct", URLs: make([]string, 101)}, true); err == nil {
		t.Fatal("missing batch bound")
	}
}

func TestDirectParallelClaims(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a, err := mediamodel.BackgroundMediaAccess(ctx, tx, "one", "cinema")
	if err != nil {
		t.Fatal(err)
	}
	_, err = mediamodel.ManageScopedImports(a, mediamodel.YoutubeInput{Op: "direct", URLs: []string{
		"https://example.org/first.mp4", "https://example.org/second.mp4",
		"https://example.org/third.mp4", "https://example.org/fourth.mp4",
	}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	started := make(chan mediamodel.YoutubeTask, 4)
	stop := make(chan struct{})
	go func() {
		defer close(stop)
		mediamodel.MediaWorkers(&s, ctx, func(c context.Context, job mediamodel.YoutubeTask) {
			started <- job
			<-c.Done()
		})
	}()
	defer func() { cancel(); <-stop }()
	claimed := map[string]bool{}
	for len(claimed) < 3 {
		select {
		case job := <-started:
			if !job.Concealed || !job.Job.Direct || claimed[job.Id] {
				t.Fatal("invalid concurrent claim")
			}
			claimed[job.Id] = true
		case <-ctx.Done():
			t.Fatal("direct downloads ran serially")
		}
	}
	var queued int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM media_imports WHERE owner='one' AND state='queued' AND concealed AND direct").Scan(&queued); err != nil || queued != 1 {
		t.Fatal("expected one waiting job", queued, err)
	}
}
