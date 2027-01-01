package cinema

import (
	"bytes"
	"context"
	cinemapkg "lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"strings"
	"testing"
	"time"
)

func TestCinemaCaptionsAndLayoutRoundtrip(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	t.Setenv("LIFEOS_CINEMA_CATALOG", "on")
	db := integrationfixtures.FinanceTestDatabase(t)
	ctx := t.Context()
	s := platform.Server{Db: db, Zone: time.UTC}
	calls := 0
	s.CatalogRead = func(ctx context.Context, addr string, maxBytes int64) ([]byte, error) {
		switch {
		case strings.Contains(addr, "catalog/series/"):
			return []byte(`{"metas":[{"id":"tt1000002","name":"North","type":"series","releaseInfo":"2005"}]}`), nil
		case strings.Contains(addr, "meta/series/"):
			return []byte(`{"meta":{"id":"tt1000002","name":"North","type":"series","releaseInfo":"2005","description":"North"}}`), nil
		case strings.Contains(addr, "poster/medium/"):
			return nil, cinemamodel.CatalogDown
		case strings.Contains(addr, "subtitles/series/tt1000002:1:2"):
			return []byte(`{"subtitles":[{"lang":"eng","url":"https://subs5.strem.io/en/download/subencoding-stremio-utf8/src-api/file/12","season":1,"episode":1},{"lang":"eng","url":"https://subs5.strem.io/en/download/subencoding-stremio-utf8/src-api/file/13","season":1,"episode":2}]}`), nil
		case strings.HasSuffix(addr, "/file/13"):
			calls++
			return []byte("1\n00:00:00,123 --> 00:00:01,800\nHello\n"), nil
		default:
			t.Errorf("unexpected provider request %s", addr)
			return nil, cinemamodel.CatalogDown
		}
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	a := cinemamodel.CinemaActor{Member: platform.Member{ID: "one"}, Quota: 2048, Age: 18, Enabled: true}
	opt := cinemamodel.DefaultCinemaOptions()
	opt.Embedded = false
	opt.Secondary = ""
	if _, e = cinemapkg.PutLayout(ctx, tx, a, cinemapkg.CinemaInput{Operation: "options", Options: opt}); e != nil {
		t.Fatal(e)
	}
	raw := bytes.Repeat([]byte{0x77}, 163840)
	copy(raw, []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42"))
	b, e := cinemapkg.CinemaBegin(ctx, tx, a, cinemapkg.CinemaInput{Purpose: "video", Metadata: cinemamodel.CinemaMeta{Title: "North S01E02", Age: 18, Kind: "Episode"}, Fingerprint: platform.RandomID(), Size: int64(len(raw))})
	if e != nil {
		t.Fatal(e)
	}
	id := b.(platform.Fields)["id"].(string)
	if _, e = cinemamodel.CinemaWrite(ctx, tx, a, id, 0, raw); e != nil {
		t.Fatal(e)
	}
	if _, e = cinemapkg.CinemaFinish(ctx, tx, a, cinemapkg.CinemaInput{ID: id, Confirm: true}); e != nil {
		t.Fatal(e)
	}
	lib, e := cinemapkg.CinemaLibrary(ctx, tx, a, "")
	if e != nil {
		t.Fatal(e)
	}
	shelf := lib.(platform.Fields)["shelves"].([]cinemamodel.CinemaShelf)[0]
	shelf.Name = "North"
	shelf.Type = "Miniseries"
	if _, e = cinemapkg.PutLayout(ctx, tx, a, cinemapkg.CinemaInput{Operation: "edit", Version: 1, Shelf: shelf}); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		state, _, _, e := cinemapkg.CaptionJob(&s, ctx, "one", id)
		if e != nil || state != "ready" {
			t.Fatal(e, state)
		}
	}
	if calls != 1 {
		t.Fatalf("downloaded %d times", calls)
	}
	check, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer check.Rollback()
	lib, e = cinemapkg.CinemaLibrary(ctx, check, a, "")
	if e != nil {
		t.Fatal(e)
	}
	items := lib.(platform.Fields)["items"].([]cinemamodel.CinemaTitle)
	if len(items) != 1 || len(items[0].Metadata.Captions) != 1 || len(items[0].Tracks) != 1 || items[0].Size != int64(len(raw)) {
		t.Fatal("lost data or duplicated subtitle")
	}
	if _, e = cinemapkg.PutLayout(ctx, check, a, cinemapkg.CinemaInput{Operation: "reset", Shelf: shelf, Confirm: true, Version: 2}); e != nil {
		t.Fatal(e)
	}
	lib, e = cinemapkg.CinemaLibrary(ctx, check, a, "")
	if e != nil || lib.(platform.Fields)["shelves"].([]cinemamodel.CinemaShelf)[0].Type != "Series" {
		t.Fatal("restore failed", e)
	}
}

func TestOwnerStorageLimits(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	t.Setenv("LIFEOS_PROJECTS_LIMIT_MB", "6144")
	call := integrationfixtures.SettingsClient(t, &s)
	const path = "v1/settings/server/storage"
	req := platform.Fields{"app": "projects", "previousMB": 6144, "limitMB": 12288}
	call("two", path, req, 403)
	call("one", path, req, 200)
	call("one", path, req, 409)
	tx, e := db.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if mb, ok := platform.StorageLimitMB(t.Context(), tx, "projects"); !ok || mb != 12288 {
		t.Fatal(mb)
	}
	_ = tx.Rollback()
	call("one", path, platform.Fields{"app": "projects", "previousMB": 12288, "reset": true}, 200)
	call("one", path, platform.Fields{"app": "cinema", "previousMB": 6144, "limitMB": 12288}, 400)
	call("one", path, platform.Fields{"app": "bad", "limitMB": 100}, 400)
	for _, app := range []string{"learning", "research"} {
		call("one", path, platform.Fields{"app": app, "previousMB": 6144, "limitMB": 12288}, 400)
	}

}
