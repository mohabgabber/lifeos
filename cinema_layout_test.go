package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCinemaAutomaticShelves(t *testing.T) {
	files := map[string]cinemaMeta{
		"pilot":  {Title: "North.S01E01", Kind: "Film"},
		"next":   {Title: "North.S02E01", Kind: "Episode"},
		"bonus":  {Title: "North.S00E03", Kind: "Episode", Season: 1},
		"film":   {Title: "Odyssey", Kind: "Film", Year: 2010},
		"cut":    {Title: "Odyssey - Extended Edition", Kind: "Film", Year: 2010},
		"sequel": {Title: "Odyssey II", Kind: "Film", Year: 2013},
		"clip":   {Title: "Family S01E01", Kind: "Home video"},
	}
	old := []cinemaCollection{{ID: "1", Name: "North", Items: []string{"pilot", "bonus"}, Manual: true}, {ID: "2", Name: "North S2", Items: []string{"next"}}}
	groups := makeShelves(files, old, cinemaLayout{})
	s := mediaShelf(groups, "pilot")
	f := mediaShelf(groups, "film")
	if len(groups) != 3 || s == nil || s.Type != "Series" || s.Slots["bonus"].Season != 0 || s.Slots["next"].Season != 2 || len(s.Items) != 3 || !slices.Equal(old[0].Items, []string{"pilot", "bonus"}) {
		t.Fatal(groups)
	}
	if f == nil || f.Type != "Movie franchise" || f.Slots["cut"].Part != f.Slots["film"].Part || f.Slots["sequel"].Part == f.Slots["film"].Part {
		t.Fatal(groups)
	}
	f.Order = "chronological"
	v := f.Slots["sequel"]
	v.Chronology = 1
	f.Slots["sequel"] = v
	for _, id := range []string{"cut", "film"} {
		v = f.Slots[id]
		v.Chronology = 2
		f.Slots[id] = v
	}
	custom := makeShelves(files, old, cinemaLayout{Groups: []cinemaShelf{*f}})
	if custom[0].Items[0] != "sequel" || !custom[0].Custom {
		t.Fatal(custom)
	}
	if g := mediaShelf(groups, "clip"); g == nil || g.Type != "Personal videos" {
		t.Fatal(groups)
	}
}

func TestCinemaCaptionSafety(t *testing.T) {
	v, e := normalizeCaptions([]byte("1\r\n00:00:01,500 --> 00:00:02,100\r\n<i>Hello</i> & friends\r\n"), 4)
	if e != nil || !strings.Contains(string(v), "01.500 --> 00:00:02.100\nHello &amp; friends") {
		t.Fatal(string(v), e)
	}
	for _, s := range []string{"not captions", "00:00:02,000 --> 00:00:01,000\nBad", "00:35:00,000 --> 00:35:01,000\nLate"} {
		if _, e := normalizeCaptions([]byte(s), 5); e == nil {
			t.Fatal(s)
		}
	}
	for _, u := range []string{"http://127.0.0.1/", "https://subs5.strem.io.evil.example/en/download/subencoding-stremio-utf8/src-api/file/1"} {
		if candidateScore(cinemaCueSource{URL: u}, cinemaTitle{}, cinemaQuery{}, cinemaSlot{}, cinemaOptions{}) >= 0 {
			t.Fatal("accepted unrelated source")
		}
	}
}

func TestCinemaCaptionsAndLayoutRoundtrip(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	t.Setenv("LIFEOS_CINEMA_CATALOG", "on")
	db := financeTestDatabase(t)
	ctx := t.Context()
	s := server{db: db, zone: time.UTC}
	calls := 0
	s.catalogRead = func(ctx context.Context, addr string, maxBytes int64) ([]byte, error) {
		switch {
		case strings.Contains(addr, "catalog/series/"):
			return []byte(`{"metas":[{"id":"tt1000002","name":"North","type":"series","releaseInfo":"2005"}]}`), nil
		case strings.Contains(addr, "meta/series/"):
			return []byte(`{"meta":{"id":"tt1000002","name":"North","type":"series","releaseInfo":"2005","description":"North"}}`), nil
		case strings.Contains(addr, "poster/medium/"):
			return nil, catalogDown
		case strings.Contains(addr, "subtitles/series/tt1000002:1:2"):
			return []byte(`{"subtitles":[{"lang":"eng","url":"https://subs5.strem.io/en/download/subencoding-stremio-utf8/src-api/file/12","season":1,"episode":1},{"lang":"eng","url":"https://subs5.strem.io/en/download/subencoding-stremio-utf8/src-api/file/13","season":1,"episode":2}]}`), nil
		case strings.HasSuffix(addr, "/file/13"):
			calls++
			return []byte("1\n00:00:00,123 --> 00:00:01,800\nHello\n"), nil
		default:
			t.Errorf("unexpected provider request %s", addr)
			return nil, catalogDown
		}
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	a := cinemaActor{member: member{ID: "one"}, quota: 2048, age: 18, enabled: true}
	opt := defaultCinemaOptions()
	opt.Embedded = false
	opt.Secondary = ""
	if _, e = putLayout(ctx, tx, a, cinemaInput{Operation: "options", Options: opt}); e != nil {
		t.Fatal(e)
	}
	raw := bytes.Repeat([]byte{0x77}, 163840)
	copy(raw, []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42"))
	b, e := cinemaBegin(ctx, tx, a, cinemaInput{Purpose: "video", Metadata: cinemaMeta{Title: "North S01E02", Age: 18, Kind: "Episode"}, Fingerprint: randomID(), Size: int64(len(raw))})
	if e != nil {
		t.Fatal(e)
	}
	id := b.(fields)["id"].(string)
	if _, e = cinemaWrite(ctx, tx, a, id, 0, raw); e != nil {
		t.Fatal(e)
	}
	if _, e = cinemaFinish(ctx, tx, a, cinemaInput{ID: id, Confirm: true}); e != nil {
		t.Fatal(e)
	}
	lib, e := cinemaLibrary(ctx, tx, a, "")
	if e != nil {
		t.Fatal(e)
	}
	shelf := lib.(fields)["shelves"].([]cinemaShelf)[0]
	shelf.Name = "North"
	shelf.Type = "Miniseries"
	if _, e = putLayout(ctx, tx, a, cinemaInput{Operation: "edit", Version: 1, Shelf: shelf}); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		state, _, _, e := s.captionJob(ctx, "one", id)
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
	lib, e = cinemaLibrary(ctx, check, a, "")
	if e != nil {
		t.Fatal(e)
	}
	items := lib.(fields)["items"].([]cinemaTitle)
	if len(items) != 1 || len(items[0].Metadata.Captions) != 1 || len(items[0].Tracks) != 1 || items[0].Size != int64(len(raw)) {
		t.Fatal("lost data or duplicated subtitle")
	}
	if _, e = putLayout(ctx, check, a, cinemaInput{Operation: "reset", Shelf: shelf, Confirm: true, Version: 2}); e != nil {
		t.Fatal(e)
	}
	lib, e = cinemaLibrary(ctx, check, a, "")
	if e != nil || lib.(fields)["shelves"].([]cinemaShelf)[0].Type != "Series" {
		t.Fatal("restore failed", e)
	}
}

func TestOwnerStorageLimits(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	t.Setenv("LIFEOS_PROJECTS_LIMIT_MB", "6144")
	call := settingsClient(t, &s)
	const path = "v1/settings/server/storage"
	req := fields{"app": "projects", "previousMB": 6144, "limitMB": 12288}
	call("two", path, req, 403)
	call("one", path, req, 200)
	call("one", path, req, 409)
	tx, e := db.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if mb, ok := storageLimitMB(t.Context(), tx, "projects"); !ok || mb != 12288 {
		t.Fatal(mb)
	}
	_ = tx.Rollback()
	call("one", path, fields{"app": "projects", "previousMB": 12288, "reset": true}, 200)
	call("one", path, fields{"app": "cinema", "previousMB": 6144, "limitMB": 12288}, 400)
	call("one", path, fields{"app": "bad", "limitMB": 100}, 400)
	for _, app := range []string{"learning", "research"} {
		call("one", path, fields{"app": app, "previousMB": 6144, "limitMB": 12288}, 400)
	}

}

func TestCinemaUndoRegroupingRestoresIndependentSlots(t *testing.T) {
	now := time.Now()
	l := cinemaLayout{Groups: []cinemaShelf{{ID: "first", Items: []string{"a", "b"}, Slots: map[string]cinemaSlot{"a": {Season: 1, Episode: 1, Through: 2}}}}}
	if err := l.rememberGroups(now); err != nil {
		t.Fatal(err)
	}
	l.Groups[0].Items[0] = "c"
	l.Groups[0].Slots["a"] = cinemaSlot{Episode: 5}
	if err := l.undoGroups(now); err != nil {
		t.Fatal(err)
	}
	if l.Groups[0].Items[0] != "a" || l.Groups[0].Slots["a"].Through != 2 {
		t.Fatal("regrouping lost earlier order")
	}
	if l.undoGroups(now) == nil {
		t.Fatal("snapshot may only be restored once")
	}
	if err := l.rememberGroups(now); err != nil {
		t.Fatal(err)
	}
	if l.undoGroups(now.Add(25*time.Hour)) == nil {
		t.Fatal("expired grouping restored")
	}
}

func TestCinemaCaptionEditIsIndependentOfPlaybackAndOtherCuts(t *testing.T) {
	now := time.Now()
	x := cinemaTitle{Purpose: "video", State: "ready", Metadata: cinemaMeta{Captions: []string{"one", "two"}}, Progress: cinemaProgress{Position: 720, Duration: 920, Favorite: true, CaptionCut: "cut-one", CaptionEdited: 1, Timing: map[string]cinemaAlignment{"two": {Offset: 2}}}}
	edit := cinemaProgress{Caption: "one", CaptionCut: "cut-one", CaptionEdited: 2, Timing: map[string]cinemaAlignment{"one": {Offset: -1.25}}}
	p, err := mergeCinemaCaption(x, edit, now)
	if err != nil || p.Position != 720 || !p.Favorite || p.Timing["one"].Offset != -1.25 || p.Timing["two"].Offset != 2 {
		t.Fatalf("unrelated progress changed: %v %v", p, err)
	}
	x.Progress = p
	edit.Caption = "off"
	edit.CaptionEdited = 1
	if state, _ := mergeCinemaCaption(x, edit, now); state.Caption != "one" {
		t.Fatal("stale device overrode a later choice")
	}
	edit.CaptionEdited = 3
	if state, err := mergeCinemaCaption(x, edit, now); err != nil || state.Caption != "off" {
		t.Fatal("explicit Off ignored")
	}
	edit.CaptionCut = "cut-two"
	if _, err := mergeCinemaCaption(x, edit, now); err == nil {
		t.Fatal("accepted timing from a different cut")
	}
	edit.CaptionCut = "cut-one"
	edit.Timing["unrelated"] = cinemaAlignment{Offset: 3}
	if _, err := mergeCinemaCaption(x, edit, now); err == nil {
		t.Fatal("unknown track accepted")
	}
}

func TestCinemaLookupProtectionDoesNotDependOnDisplayOrShelfOrder(t *testing.T) {
	a := cinemaActor{age: 18}
	x := cinemaTitle{ID: "one", Metadata: cinemaMeta{Kind: "Film"}}
	layout := cinemaLayout{Groups: []cinemaShelf{{Items: []string{"one"}, Type: "Films"}}}
	if !cinemaLookupEligible(a, x, layout) {
		t.Fatal("regular movie excluded")
	}
	for _, restricted := range []cinemaActor{{age: 17}, {age: 18, proof: "concealed"}, {age: 18, member: member{Restricted: true}}} {
		if cinemaLookupEligible(restricted, x, layout) {
			t.Fatal("profile must not perform lookup")
		}
	}
	personal := x
	personal.Metadata.Kind = "Home video"
	if cinemaLookupEligible(a, personal, layout) {
		t.Fatal("manual film shelf cannot enable lookup")
	}
	layout.Options.Original = true
	layout.Groups = append(layout.Groups, cinemaShelf{Items: []string{"one"}, Type: "Personal videos"})
	if cinemaLookupEligible(a, x, layout) {
		t.Fatal("personal shelf was ignored")
	}
}
