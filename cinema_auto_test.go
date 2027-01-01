package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCinemaAutomaticTransfers(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	m := member{ID: "one", Role: "owner"}
	c := &transferClient{label: "lifeos-check", stage: t.TempDir()}
	j := transferJob{ID: strings.Repeat("a", 40), Name: "Holiday reels", Dir: "/stage/lifeos-check-test", Labels: []string{c.label}, Metadata: 1, Percent: 1, Unchecked: 120}
	dir := filepath.Join(c.stage, "lifeos-check-test", "Season")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"S01E10.mp4", "S01E02.mp4", "duplicate.mp4", "fake.mkv", "unused.mp4", "note.txt"} {
		data := make([]byte, cinemaChunk+48)
		copy(data, []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
		if i != 2 {
			data[len(data)-1] = byte(i)
		}
		if i == 3 {
			data[4] = 0
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		size := int64(len(data))
		j.Files = append(j.Files, transferFile{Name: "Season/" + name, Length: size, Completed: size})
		j.Wanted = append(j.Wanted, 1)
	}
	j.Wanted[4] = 0
	var mu sync.Mutex
	var methods []string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method    string
			Arguments transferArgs
		}
		if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
			t.Error(e)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		methods = append(methods, req.Method)
		args := transferArgs{}
		switch req.Method {
		case "torrent-add":
			if req.Arguments["paused"] != true {
				t.Error("started before configuring limits")
			}
			args["torrent-added"] = transferArgs{"hashString": j.ID}
		case "torrent-set":
			a := req.Arguments
			if a["seedRatioLimit"] != float64(0) || a["downloadLimited"] != false || a["uploadLimited"] != false || a["honorsSessionLimits"] != true {
				t.Error("unexpected transfer limits")
			}
		case "torrent-get":
			args["torrents"] = []transferJob{j}
		}
		json.NewEncoder(w).Encode(transferArgs{"result": "success", "arguments": args})
	}))
	defer remote.Close()
	c.address = remote.URL
	ctx := t.Context()
	if _, e := c.manage(ctx, transferAction{Action: "add", Magnet: "magnet:?xt=urn:btih:" + j.ID, Confirm: true}); e != nil {
		t.Fatal(e)
	}
	scan := func() {
		t.Helper()
		if e := s.scanCinemaTransfers(ctx, c, m); e != nil {
			t.Fatal(e)
		}
	}
	scan()
	scan()
	mu.Lock()
	if !slices.Equal(methods, []string{"torrent-get", "torrent-add", "torrent-set", "torrent-start", "torrent-get", "torrent-verify", "torrent-get"}) {
		t.Error(methods)
	}
	j.Verified = 120
	j.Unchecked = 0
	mu.Unlock()
	count := func(n int) {
		t.Helper()
		var got int
		if err := db.QueryRow("SELECT count(*) FROM cinema_objects").Scan(&got); err != nil || got != n {
			t.Fatalf("objects %d want %d: %v", got, n, err)
		}
	}
	count(0)
	// Simulate a staged file becoming unavailable. Other titles should appear now.
	tmp := filepath.Join(dir, "S01E02.mp4")
	if err := os.Rename(tmp, tmp+".part"); err != nil {
		t.Fatal(err)
	}
	scan()
	count(1)
	if err := os.Rename(tmp+".part", tmp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE cinema_collections SET changed=now()-interval '3 minutes' WHERE phase='retry'"); err != nil {
		t.Fatal(err)
	}
	scan()
	scan()
	count(2)
	var sealed []byte
	var skipped int
	if e := db.QueryRow("SELECT name,skipped FROM cinema_collections WHERE phase='done'").Scan(&sealed, &skipped); e != nil || bytes.Contains(sealed, []byte(j.Name)) || skipped != 1 {
		t.Fatalf("completion: %v, skipped %d", e, skipped)
	}
	api := s.handler()
	type result struct {
		IDs         []string
		Image       []byte
		Items       []cinemaTitle
		Collections []cinemaCollection
	}
	call := func(actor, action string, group cinemaCollection, status int) result {
		t.Helper()
		payload := fields{"collection": group}
		if action == "package" {
			action = "library"
			payload["operation"] = "package"
		}
		data, _ := json.Marshal(payload)
		r := httptest.NewRequest("POST", cinemaRoot+action, bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Cinema-Scope", "library")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d want %d %.160s", action, w.Code, status, w.Body.String())
		}
		var out result
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	lib := call("one", "library", cinemaCollection{}, 200)
	if len(lib.Items) != 2 || len(lib.Collections) != 1 || lib.Collections[0].Name != j.Name || len(lib.Collections[0].Items) != 2 {
		t.Fatalf("incorrect private library %+v", lib)
	}
	other := call("two", "library", cinemaCollection{}, 200)
	if len(other.Items)+len(other.Collections) > 0 {
		t.Fatal("private content exposed")
	}
	g := lib.Collections[0]
	for _, v := range lib.Items {
		if v.ID == g.Items[0] && v.Metadata.Episode != 2 {
			t.Fatal("retry changed episode order")
		}
	}
	call("two", "collection", g, 404)
	invalid := g
	invalid.Items = []string{g.Items[0], g.Items[0]}
	call("one", "collection", invalid, 409)
	g.Name = "Winter"
	slices.Reverse(g.Items)
	call("one", "collection", g, 200)
	call("one", "collection", g, 409)
	scan()
	saved := call("one", "library", cinemaCollection{}, 200).Collections[0]
	if saved.Name != g.Name || !slices.Equal(g.Items, saved.Items) || saved.Revision != g.Revision+1 {
		t.Fatal("lost collection edit")
	}
	// An older manual import has videos but no persisted collection.
	if _, err := db.Exec("DELETE FROM cinema_collections WHERE id=$1", g.ID); err != nil {
		t.Fatal(err)
	}
	photo, _ := base64.StdEncoding.DecodeString(profilePicture(t, 480, 720))
	manual := cinemaCollection{Name: "Archive", Items: g.Items, CoverPhoto: &photo}
	if ids := call("one", "package", cinemaCollection{}, 200).IDs; len(ids) != 2 || !slices.Contains(ids, g.Items[0]) || !slices.Contains(ids, g.Items[1]) {
		t.Fatal("eligible package IDs missing")
	}
	if len(call("two", "package", cinemaCollection{}, 200).IDs) != 0 {
		t.Fatal("another member could see private video IDs")
	}
	call("two", "collection", manual, 404)
	call("one", "collection", manual, 200)
	if len(call("one", "package", cinemaCollection{}, 200).IDs) != 0 {
		t.Fatal("already collected videos offered for import")
	}
	call("one", "collection", manual, 409)
	restored := call("one", "library", cinemaCollection{}, 200)
	if len(restored.Collections) != 1 || !slices.Equal(restored.Collections[0].Items, manual.Items) || len(restored.Items) != 2 {
		t.Fatal("manual import duplicated")
	}
	group := restored.Collections[0]
	if !group.HasCover || group.CoverPhoto != nil {
		t.Fatal("cover missing or eager")
	}
	call("two", "cover", group, 404)
	read := func() []byte { return call("one", "cover", group, 200).Image }
	got := read()
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(got))
	if err != nil || cfg.Width != 480 || cfg.Height != 720 {
		t.Fatal("invalid cover")
	}
	var encrypted []byte
	if err = db.QueryRow("SELECT cover FROM cinema_collections WHERE id=$1", group.ID).Scan(&encrypted); err != nil || bytes.Contains(encrypted, got) {
		t.Fatal("unencrypted cover")
	}
	group.Name = "Retitled"
	call("one", "collection", group, 200)
	group.Revision++
	if !bytes.Equal(read(), got) {
		t.Fatal("rename lost artwork")
	}
	broken := []byte("<svg/>")
	group.CoverPhoto = &broken
	call("one", "collection", group, 400)
	if !bytes.Equal(read(), got) {
		t.Fatal("invalid update replaced cover")
	}
	replacement, _ := base64.StdEncoding.DecodeString(profilePicture(t, 320, 400))
	group.CoverPhoto = &replacement
	call("one", "collection", group, 200)
	group.Revision++
	if bytes.Equal(read(), got) {
		t.Fatal("stale photo")
	}
	empty := []byte{}
	group.CoverPhoto = &empty
	call("one", "collection", group, 200)
	call("one", "cover", group, 404)
	if call("one", "library", cinemaCollection{}, 200).Collections[0].HasCover {
		t.Fatal("cover was not removed")
	}
	t.Setenv("CINEMA_WORKER_KEY", strings.Repeat("x", 40))
	t.Setenv("LIFEOS_CINEMA_WORKER", "http://127.0.0.1:8090")
	for _, quality := range []string{"360p", "480p", "720p", "1080p", "status", "1080p"} {
		data, _ := json.Marshal(fields{"id": g.Items[0], "quality": quality})
		r := httptest.NewRequest("POST", cinemaRoot+"render", bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer one")
		r.Header.Set("X-Cinema-Scope", "library")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 200 || quality == "status" && !strings.Contains(w.Body.String(), "1080p") {
			t.Errorf("profile %s: %s", quality, w.Body.String())
		}
	}
	var queued int
	if err := db.QueryRow("SELECT count(*) FROM cinema_renders WHERE state='queued'").Scan(&queued); err != nil || queued != 4 {
		t.Fatalf("profiles queued %d: %v", queued, err)
	}

}

func TestCinemaEpisodeOrdering(t *testing.T) {
	j := transferJob{}
	for _, name := range []string{"Clip 10.mp4", "S02E01.mkv", "S01E10.mp4", "S1E2.mp4", "Clip 2.mp4", "../escape.mp4", "unselected.mp4"} {
		j.Files = append(j.Files, transferFile{Name: name, Length: 3, Completed: 3})
		j.Wanted = append(j.Wanted, 1)
	}
	j.Wanted[len(j.Wanted)-1] = 0
	names := []string{}
	for _, file := range videoFiles(j) {
		names = append(names, file.Name)
	}
	if !slices.Equal(names, []string{"S1E2.mp4", "S01E10.mp4", "S02E01.mkv", "Clip 2.mp4", "Clip 10.mp4"}) {
		t.Fatal(names)
	}
}
