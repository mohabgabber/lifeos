package main

import (
	"bytes"
	"math"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCinemaCompatibility(t *testing.T) {
	if liveManifest(-1, 0) != "" || liveManifest(86401, 0) != "" || !strings.Contains(liveManifest(7.5, 0), "#EXTINF:1.500000,\ncompatible.1.ts\n#EXT-X-ENDLIST") || !strings.Contains(liveManifest(22, 2), "compatible.2a.ts\n#EXTINF:3.000000,\ncompatible.2b.ts") {
		t.Fatal("bad HLS bounds")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, e := exec.LookPath(tool); e != nil {
			t.Skip("requires local ffmpeg and ffprobe")
		}
	}
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	s := server{db: financeTestDatabase(t), zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=size=128x72:rate=10", "-t", "8", "-c:v", "mpeg4", "-f", "mp4", "-movflags", "frag_keyframe+empty_moov", "pipe:1")
	data, e := cmd.Output()
	if e != nil || len(data) > cinemaChunk {
		t.Fatal("fixture", e)
	}
	sealed, e := cinemaPart("one", false, "clip", 0, data, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("INSERT INTO cinema_objects(id,owner,concealed,share,purpose,state,media_type,bytes,received,metadata,fingerprint,age) VALUES('clip','one',false,true,'video','ready','video/mp4',$1,$1,'','fixture',0)", len(data)); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("INSERT INTO cinema_chunks VALUES('clip',0,$1)", sealed); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("INSERT INTO cinema_streams(token,session_key,object_id,parent,proof,expires) VALUES($1,$2,'clip','clip','',now()+interval '1 hour')", digest("ticket"), digest("two")); e != nil {
		t.Fatal(e)
	}
	api := s.handler()
	get := func(file string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, cinemaRoot+"play/ticket/"+file, nil)
		req.Header.Set("Authorization", "Bearer two")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s got %d %.120s", file, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	if !bytes.Contains(get("compatible.json", 200), []byte(`"compatible":true`)) {
		t.Fatal("codec detection")
	}
	if _, ok := s.cinemaProbes.get("clip"); !ok {
		t.Fatal("probe not reused")
	}
	if !bytes.Contains(get("compatible.m3u8", 200), []byte("compatible.0a.ts")) {
		t.Fatal("playlist")
	}
	for part, start := range map[string]float64{"compatible.0a.ts": 0, "compatible.0b.ts": 3, "compatible.0.ts": 0, "compatible.1.ts": 6} {
		raw := get(part, 200)
		if len(raw) < 188 || raw[0] != 0x47 {
			t.Fatal("invalid MPEG transport stream")
		}
		probe := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=start_time", "-of", "default=nw=1:nk=1", "-f", "mpegts", "pipe:0")
		probe.Stdin = bytes.NewReader(raw)
		stamp, e := probe.Output()
		actual, parseErr := strconv.ParseFloat(strings.TrimSpace(string(stamp)), 64)
		if e != nil || parseErr != nil || math.Abs(start-actual) > 0.1 {
			t.Fatalf("%s expected timestamp %v, got %q (%v)", part, start, stamp, e)
		}
	}
	if _, e = s.db.Exec("UPDATE cinema_objects SET share=false WHERE id='clip'"); e != nil {
		t.Fatal(e)
	}
	get("compatible.1.ts", 404)
	get("compatible.json", 404)
	get("compatible.m3u8", 404)
}
