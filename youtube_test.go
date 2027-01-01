package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestYouTubeLinks(t *testing.T) {
	for _, link := range []string{"https://youtube.com/watch?v=example0001&t=9", "https://m.youtube.com/shorts/example0001", "https://youtu.be/example0001?si=a", "music.youtube.com/watch?v=example0001", "https://www.youtube.com/live/example0001"} {
		j, e := youtubeLink(link)
		if e != nil || j.Source != "example0001" || j.Playlist {
			t.Fatal(link, e)
		}
	}
	for _, link := range []string{"https://youtube.com.evil.test/watch?v=example0001", "https://youtube.com@localhost/watch?v=example0001", "http://127.0.0.1/playlist?list=example0001", "https://youtube.com/random?list=example0001", "https://youtu.be/sample", "file:///etc/hosts", "https://youtube.com/watch?v=example0001&list=../../unsafe"} {
		if _, e := youtubeLink(link); e == nil {
			t.Fatal("accepted", link)
		}
	}
}

func TestYouTubeImports(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	key := strings.Repeat("b", 64)
	var calls atomic.Int32
	var fail atomic.Bool
	var challenged atomic.Int32
	fail.Store(true)
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID, Mode string }
		if r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("X-LifeOS-Import-Errors") != "2" || r.URL.Path != "/fetch" || json.NewDecoder(r.Body).Decode(&req) != nil {
			w.WriteHeader(403)
			return
		}
		if req.Mode == "playlist" {
			_ = json.NewEncoder(w).Encode(fields{"title": "Road trip", "ids": []string{"example0001", "example0002", "example0003", "example0001"}})
			return
		}
		calls.Add(1)
		if req.Mode == "mp4" && req.ID == "example0002" && challenged.Add(1) <= 2 {
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"error":"verification"}`))
			return
		}
		if req.ID == "example0002" && fail.Swap(false) {
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"error":"unavailable"}`))
			return
		}
		b := make([]byte, appChunk+129)
		if req.Mode == "mp3" {
			copy(b, []byte{0xff, 0xfb, 0x90, 0x00})
			w.Header().Set("Content-Type", "audio/mpeg")
		} else {
			copy(b, "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42")
			w.Header().Set("Content-Type", "video/mp4")
		}
		copy(b[appChunk:], req.ID)
		w.Header().Set("X-Metadata", base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(`{"title":%q,"artist":"Example","duration":30}`, req.ID))))
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = w.Write(b)
	}))
	defer worker.Close()
	t.Setenv("LIFEOS_YOUTUBE_KEY", key)
	t.Setenv("LIFEOS_YOUTUBE_WORKER", worker.URL)
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	api := s.handler()
	call := func(member, op string, data fields, status int) fields {
		t.Helper()
		raw, _ := json.Marshal(data)
		req := httptest.NewRequest("POST", "/api/v1/"+op, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+member)
		req.Header.Set("X-Cinema-Scope", "library")
		req.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %d %.120s", op, w.Code, w.Body.String())
		}
		var out fields
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	for _, favorite := range []bool{true, true, false} {
		data := call("one", "preferences/favorite", fields{"app": "music", "favorite": favorite}, 200)
		if data["defaultApp"] != "home" || slices.Contains(data["favorites"].([]any), any("music")) != favorite {
			t.Fatal(data)
		}
	}
	call("one", "preferences/favorite", fields{"app": "unknown", "favorite": true}, 400)
	for _, app := range []string{"music", "cinema"} {
		manage := func(op, id string) fields {
			return call("one", app+"/youtube", fields{"youtube": fields{"op": op, "url": "https://www.youtube.com/playlist?list=PL1234567890", "id": id}}, 200)
		}
		id := manage("add", "")["id"].(string)
		call("two", app+"/youtube", fields{"youtube": fields{"op": "cancel", "id": id}}, 404)
		manage("cancel", id)
		manage("retry", id)
		drain := func() {
			ctx, cancel := context.WithCancel(context.Background())
			stop := make(chan struct{})
			go func() { defer close(stop); s.youtubeWorker(ctx) }()
			defer func() { cancel(); <-stop }()
			for i := 0; i < 400; i++ {
				var state string
				var delayed bool
				if e := db.QueryRow("SELECT state, available>now()+interval '15 minutes' FROM media_imports WHERE id=$1", id).Scan(&state, &delayed); e != nil {
					t.Fatal(e)
				}
				if state == "queued" && delayed || state != "queued" && state != "running" {
					return
				}
				time.Sleep(25 * time.Millisecond)
			}
			t.Fatal("worker stalled")
		}
		drain()
		if app == "cinema" {
			for _, want := range []string{"queued", "failed"} {
				j := manage("list", "")["jobs"].([]any)[0].(fields)
				if j["status"] != want || j["error"] != "verification" || j["done"] != float64(1) || j["failed"] != float64(0) {
					t.Fatal(j)
				}
				if want == "queued" {
					if _, err := db.Exec("UPDATE media_imports SET available=now() WHERE id=$1", id); err != nil {
						t.Fatal(err)
					}
				} else {
					manage("retry", id)
				}
				drain()
			}
		}
		if app == "music" {
			j := manage("list", "")["jobs"].([]any)[0].(fields)
			if j["status"] != "partial" || j["failed"] != float64(1) {
				t.Fatal(j)
			}
			manage("retry", id)
			drain()
		}
		j := manage("list", "")["jobs"].([]any)[0].(fields)
		if j["status"] != "complete" || j["done"] != float64(3) || j["skipped"] != float64(1) {
			t.Fatal(j)
		}
		entries := call("one", app+"/library", fields{}, 200)["items"].([]any)
		var order []any
		names := map[any]any{}
		for _, v := range entries {
			x := v.(fields)
			if app == "music" {
				d := x["data"].(fields)
				if x["kind"] == "playlist" {
					order = d["ids"].([]any)
				} else {
					names[x["id"]] = d["title"]
					if d["artist"] != "Example" {
						t.Fatal("artist missing")
					}
				}
			} else {
				title := x["metadata"].(fields)["title"]
				n := x["progress"].(fields)["playlistOrder"].(fields)["Road trip"]
				if title != fmt.Sprintf("example%04d", int(n.(float64))) {
					t.Fatal("cinema order", title, n)
				}
			}
		}
		if app == "music" && (len(order) != 3 || names[order[0]] != "example0001" || names[order[1]] != "example0002" || names[order[2]] != "example0003") {
			t.Fatal(order, names)
		}
		if len(call("two", app+"/library", fields{}, 200)["items"].([]any)) != 0 {
			t.Fatal("private media leaked")
		}
		manage("dismiss", id)
		id = call("one", app+"/youtube", fields{"youtube": fields{"op": "add", "url": "https://youtu.be/example0001"}}, 200)["id"].(string)
		drain()
		if len(call("one", app+"/library", fields{}, 200)["items"].([]any)) != len(entries) {
			t.Fatal("duplicate")
		}
	}
	if calls.Load() != 9 {
		t.Fatal("unnecessary downloads", calls.Load())
	}
}
