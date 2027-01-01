package main

import (
	"bytes"
	"image/jpeg"
	"os/exec"
	"testing"
)

func TestPrivateFrame(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, e := exec.LookPath(tool); e != nil {
			t.Skip("needs local ffmpeg")
		}
	}
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	s := server{db: financeTestDatabase(t)}
	ctx := t.Context()
	raw, e := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=black:s=160x90:r=10:d=4", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=10:d=6", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-c:v", "mpeg4", "-f", "mp4", "-movflags", "frag_keyframe+empty_moov", "pipe:1").Output()
	if e != nil || len(raw) > cinemaChunk {
		t.Fatal("make video", e)
	}
	for _, id := range []string{"regular", "private"} {
		hidden := id == "private"
		cipher, e := cinemaPart("one", hidden, id, 0, raw, true)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.db.Exec("INSERT INTO cinema_objects(id,owner,concealed,purpose,state,media_type,bytes,received,metadata,fingerprint) VALUES($1,'one',$2,'video','ready','video/mp4',$3,$3,'','test')", id, hidden, len(raw)); e != nil {
			t.Fatal(e)
		}
		if _, e = s.db.Exec("INSERT INTO cinema_chunks VALUES($1,0,$2)", id, cipher); e != nil {
			t.Fatal(e)
		}
	}
	if ok, e := s.privateFrameJob(ctx); !ok || e != nil {
		t.Fatal(ok, e)
	}
	if ok, e := s.privateFrameJob(ctx); ok || e != nil {
		t.Fatal("duplicate job", ok, e)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	actor := cinemaActor{member: member{ID: "one"}, proof: "fixture", age: 18}
	ids, e := privateFrameIDs(ctx, tx, actor)
	if e != nil || len(ids) != 1 || ids[0] != "private" {
		t.Fatal("private frame not generated", e, ids)
	}
	res, e := privateFrame(ctx, tx, actor, "private")
	if e != nil {
		t.Fatal(e)
	}
	img := res.(fields)["image"].([]byte)
	if _, e = jpeg.Decode(bytes.NewReader(img)); e != nil || frameInterest(img) < 5 {
		t.Fatal("returned a blank or invalid frame", e)
	}
	var sealed []byte
	if e = tx.QueryRow("SELECT image FROM cinema_private_frames WHERE item='private'").Scan(&sealed); e != nil || bytes.Equal(sealed, img) {
		t.Fatal("not sealed", e)
	}
	for _, other := range []cinemaActor{{member: member{ID: "one"}, age: 18}, {member: member{ID: "two"}, proof: "other", age: 18}} {
		if _, e = privateFrame(ctx, tx, other, "private"); e == nil {
			t.Fatal("unauthorized frame")
		}
	}
	if _, e = tx.Exec("DELETE FROM cinema_objects WHERE id='private'"); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = tx.QueryRow("SELECT count(*) FROM cinema_private_frames").Scan(&n); e != nil || n != 0 {
		t.Fatal("orphaned thumbnail", e)
	}
}
