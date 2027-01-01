package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestHiddenCollectionCover(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	ctx := t.Context()
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	a := cinemaActor{member: member{ID: "one"}, age: 18, enabled: true, proof: "private-fixture"}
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
	var buf bytes.Buffer
	if e = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 10, 10))); e != nil {
		t.Fatal(e)
	}
	photo := buf.Bytes()
	in := cinemaInput{Operation: "edit", Version: shelf.Revision, Shelf: shelf}
	in.Collection.CoverPhoto = &photo
	if _, e = putLayout(ctx, tx, a, in); e != nil {
		t.Fatal(e)
	}
	layout, e := readLayout(ctx, tx, a)
	if e != nil || len(layout.Groups) != 1 {
		t.Fatalf("missing private shelf: %v", e)
	}
	cover := layout.Groups[0].CoverID
	if cover == "" {
		t.Fatal("missing cover")
	}
	result, e := layoutCover(ctx, tx, a, cover)
	if e != nil || len(result.(fields)["image"].([]byte)) == 0 {
		t.Fatalf("cover unavailable: %v", e)
	}
	a.proof = ""
	if _, e = layoutCover(ctx, tx, a, cover); e == nil {
		t.Fatal("private cover leaked into ordinary library")
	}

	a.proof = "private-fixture"
	x, err := cinemaOne(ctx, tx, a, id, false)
	if err != nil || x.Shared {
		t.Fatalf("invalid private video: %v", err)
	}
	if _, err = putLayout(ctx, tx, a, cinemaInput{Operation: "share", Shared: true, Confirm: true, Version: layout.Revision, Shelf: layout.Groups[0]}); err == nil {
		t.Fatal("shared private shelf")
	}
	cmd := cinemaInput{ID: id, Version: x.Version}
	if err = cinemaChange(ctx, tx, a, "delete", cmd); err == nil {
		t.Fatal("deleted without confirmation")
	}
	cmd.Confirm = true
	cmd.Version++
	if err = cinemaChange(ctx, tx, a, "delete", cmd); err == nil {
		t.Fatal("deleted stale title")
	}
	cmd.Version = x.Version
	if err = cinemaStoreProgress(ctx, tx, a, id, x.Progress); err != nil {
		t.Fatal(err)
	}
	if err = cinemaChange(ctx, tx, a, "delete", cmd); err != nil {
		t.Fatal(err)
	}
	var remains bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM cinema_objects WHERE id=$1) OR EXISTS(SELECT FROM cinema_chunks WHERE object_id=$1) OR EXISTS(SELECT FROM cinema_personal WHERE object_id=$1)", id).Scan(&remains); err != nil || remains {
		t.Fatalf("video or progress remains: %v", err)
	}
}
