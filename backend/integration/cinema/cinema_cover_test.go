package cinema

import (
	"bytes"
	"image"
	"image/png"
	"lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
)

func TestHiddenCollectionCover(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	ctx := t.Context()
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	a := cinemamodel.CinemaActor{Member: platform.Member{ID: "one"}, Age: 18, Enabled: true, Proof: "private-fixture"}
	raw := bytes.Repeat([]byte{0x77}, 163840)
	copy(raw, []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42"))
	b, e := cinema.CinemaBegin(ctx, tx, a, cinema.CinemaInput{Purpose: "video", Metadata: cinemamodel.CinemaMeta{Title: "North S01E02", Age: 18, Kind: "Episode"}, Fingerprint: platform.RandomID(), Size: int64(len(raw))})
	if e != nil {
		t.Fatal(e)
	}
	id := b.(platform.Fields)["id"].(string)
	if _, e = cinemamodel.CinemaWrite(ctx, tx, a, id, 0, raw); e != nil {
		t.Fatal(e)
	}
	if _, e = cinema.CinemaFinish(ctx, tx, a, cinema.CinemaInput{ID: id, Confirm: true}); e != nil {
		t.Fatal(e)
	}
	lib, e := cinema.CinemaLibrary(ctx, tx, a, "")
	if e != nil {
		t.Fatal(e)
	}
	shelf := lib.(platform.Fields)["shelves"].([]cinemamodel.CinemaShelf)[0]
	var buf bytes.Buffer
	if e = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 10, 10))); e != nil {
		t.Fatal(e)
	}
	photo := buf.Bytes()
	in := cinema.CinemaInput{Operation: "edit", Version: shelf.Revision, Shelf: shelf}
	in.Collection.CoverPhoto = &photo
	if _, e = cinema.PutLayout(ctx, tx, a, in); e != nil {
		t.Fatal(e)
	}
	layout, e := cinemamodel.ReadLayout(ctx, tx, a)
	if e != nil || len(layout.Groups) != 1 {
		t.Fatalf("missing private shelf: %v", e)
	}
	cover := layout.Groups[0].CoverID
	if cover == "" {
		t.Fatal("missing cover")
	}
	result, e := cinemamodel.LayoutCover(ctx, tx, a, cover)
	if e != nil || len(result.(platform.Fields)["image"].([]byte)) == 0 {
		t.Fatalf("cover unavailable: %v", e)
	}
	a.Proof = ""
	if _, e = cinemamodel.LayoutCover(ctx, tx, a, cover); e == nil {
		t.Fatal("private cover leaked into ordinary library")
	}

	a.Proof = "private-fixture"
	x, err := cinemamodel.CinemaOne(ctx, tx, a, id, false)
	if err != nil || x.Shared {
		t.Fatalf("invalid private video: %v", err)
	}
	if _, err = cinema.PutLayout(ctx, tx, a, cinema.CinemaInput{Operation: "share", Shared: true, Confirm: true, Version: layout.Revision, Shelf: layout.Groups[0]}); err == nil {
		t.Fatal("shared private shelf")
	}
	cmd := cinema.CinemaInput{ID: id, Version: x.Version}
	if err = cinema.CinemaChange(ctx, tx, a, "delete", cmd); err == nil {
		t.Fatal("deleted without confirmation")
	}
	cmd.Confirm = true
	cmd.Version++
	if err = cinema.CinemaChange(ctx, tx, a, "delete", cmd); err == nil {
		t.Fatal("deleted stale title")
	}
	cmd.Version = x.Version
	if err = cinemamodel.CinemaStoreProgress(ctx, tx, a, id, x.Progress); err != nil {
		t.Fatal(err)
	}
	if err = cinema.CinemaChange(ctx, tx, a, "delete", cmd); err != nil {
		t.Fatal(err)
	}
	var remains bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM cinema_objects WHERE id=$1) OR EXISTS(SELECT FROM cinema_chunks WHERE object_id=$1) OR EXISTS(SELECT FROM cinema_personal WHERE object_id=$1)", id).Scan(&remains); err != nil || remains {
		t.Fatalf("video or progress remains: %v", err)
	}
}
