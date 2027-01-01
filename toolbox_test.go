package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestToolboxValidation(t *testing.T) {
	recipe := tbRecipe{Title: "Scans", Pattern: "{name}", Steps: []tbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}}}
	ids := []string{}
	files := map[string]tbSource{}
	names := map[string]bool{}
	for i := range 300 {
		id := fmt.Sprint(i)
		ids = append(ids, id)
		files[id] = tbSource{Name: "Page.png", Size: 1200}
	}
	j, e := tbPlan(recipe, ids, files)
	if e != nil || len(j.Tasks) != 300 {
		t.Fatal(e)
	}
	for _, task := range j.Tasks {
		if names[task.Name] || !strings.HasSuffix(task.Name, ".pdf") {
			t.Fatal(task.Name)
		}
		names[task.Name] = true
	}
	if _, e = tbPlan(recipe, append(ids, "other"), files); e == nil {
		t.Fatal("count")
	}
	for _, step := range []tbStep{{Op: "resize", Args: map[string]string{"edge": "0"}}, {Op: "image", Args: map[string]string{"format": "x"}}, {Op: "shell"}, {Op: "merge"}, {Op: "hash", Args: map[string]string{"unknown": "1"}}} {
		if _, e = tbPlan(tbRecipe{Title: "bad", Steps: []tbStep{step}}, ids[:1], files); e == nil {
			t.Fatal(step.Op)
		}
	}
	if tbSafe("../private/a") != "__private_a" && strings.ContainsAny(tbSafe("../private/a"), "/\\") {
		t.Fatal("unsafe")
	}
}
func TestToolboxRedactionCoordinates(t *testing.T) {
	for _, frame := range []string{"", "sheet", "visible"} {
		args := map[string]string{"boxes": "1,10.2,20,89.8,80\n2,0,0,100,100"}
		if frame != "" {
			args["frame"] = frame
		}
		r := tbRecipe{Title: "Copy", Steps: []tbStep{{Op: "redact", Args: args}}}
		if e := tbCheckRecipe(&r); e != nil || frame == "" && args["frame"] != "sheet" {
			t.Fatal("page area", e)
		}
	}
	for _, bad := range []string{"1,0,0,0,8", "10,1,1,100,99", "1,20,4,3", "2,nan,0,1,2", "0,1,1,2,3", "81,0,0,1,1"} {
		r := tbRecipe{Title: "Bad", Steps: []tbStep{{Op: "redact", Args: map[string]string{"boxes": bad}}}}
		if tbCheckRecipe(&r) == nil {
			t.Fatal("bad rectangle", bad)
		}
	}
}

func TestToolboxQueue(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	key := strings.Repeat("a", 64)
	t.Setenv("LIFEOS_TOOLBOX_KEY", key)
	var once atomic.Bool
	var calls atomic.Int32
	gate := make(chan struct{}, 1)
	started := make(chan struct{}, 1)
	processor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key || r.URL.Path != "/step" {
			w.WriteHeader(403)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_, raw, valid := bytes.Cut(b, []byte{10})
		if !valid || len(raw) == 0 {
			w.WriteHeader(400)
			return
		}
		if calls.Add(1) == 1 {
			started <- struct{}{}
			select {
			case <-gate:
			case <-time.After(8 * time.Second):
			}
		}
		if string(raw) == "bad" && !once.Swap(true) {
			w.WriteHeader(422)
			return
		}
		w.Write(append(raw, '!'))
	}))
	defer processor.Close()
	t.Setenv("LIFEOS_TOOLBOX_WORKER", processor.URL)
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	api := s.handler()
	request := func(method, user, path string, data any, code int) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(data)
		if body, ok := data.([]byte); ok {
			b = body
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+user)
		req.Header.Set("X-Ledger", "1")
		if id, ok := strings.CutPrefix(path, "/api/v1/toolbox/chunk?"); ok {
			req.Header.Set("X-Upload", id)
			req.Header.Set("X-Offset", "0")
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s expected %d got %d %s", path, code, w.Code, w.Body.String())
		}
		return w
	}
	post := func(name string, p fields, status int) fields {
		t.Helper()
		w := request("POST", "one", "/api/v1/toolbox/"+name, p, status)
		var out fields
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	ids := []string{}
	for _, txt := range []string{"good", "bad"} {
		meta := fields{"name": "item.txt", "size": len(txt), "fingerprint": randomID()}
		begin := post("begin", meta, 200)
		id := begin["id"].(string)
		if len(begin["savedParts"].([]any)) != 0 {
			t.Fatal("new file already has chunks")
		}
		request("POST", "one", "/api/v1/toolbox/chunk?"+id, []byte(txt), 200)
		resumed := post("begin", meta, 200)
		parts := resumed["savedParts"].([]any)
		if resumed["id"] != id || len(parts) != 1 || parts[0] != fmt.Sprintf("%x", sha256.Sum256([]byte(txt))) {
			t.Fatal("wrong resumable bytes")
		}
		ids = append(ids, post("finish", fields{"id": id}, 200)["id"].(string))
	}
	request("POST", "two", "/api/v1/toolbox/stream", fields{"id": ids[0], "slot": "original"}, 404)
	recipe := fields{"files": ids, "recipe": tbRecipe{Title: "Repeat", Steps: []tbStep{{Op: "rename"}, {Op: "rename"}}}}
	post("plan", recipe, 200)
	job := post("run", recipe, 200)["id"].(string)
	action := fields{"id": job}
	post("pause", action, 200)
	if s.tbProcess(t.Context()) {
		t.Fatal("ran while paused")
	}
	post("resume", action, 200)
	finished := make(chan bool, 1)
	go func() { finished <- s.tbProcess(t.Context()) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker unavailable")
	}
	request("GET", "one", "/api/v1/finance/transactions", nil, 200)
	gate <- struct{}{}
	if !<-finished || !s.tbProcess(t.Context()) || !s.tbProcess(t.Context()) {
		t.Fatal("not processed")
	}
	state := func(expected string) {
		t.Helper()
		var status string
		if err := db.QueryRow("SELECT parent FROM lifeos_item WHERE id=$1", job).Scan(&status); err != nil || status != expected {
			t.Fatal(status, err)
		}
	}
	state("partial")
	post("retry", action, 200)
	if !s.tbProcess(t.Context()) || !s.tbProcess(t.Context()) || calls.Load() != 5 {
		t.Fatal("retry repeated successes")
	}
	state("complete")
	request("GET", "two", "/api/v1/toolbox/archive/"+job, nil, 404)
	buf := request("GET", "one", "/api/v1/toolbox/archive/"+job, nil, 200).Body.Bytes()
	z, e := zip.NewReader(bytes.NewReader(buf), int64(len(buf)))
	if e != nil || len(z.File) != 3 {
		t.Fatal("archive", e, len(buf))
	}
	f, _ := z.File[0].Open()
	defer f.Close()
	b, e := io.ReadAll(f)
	if e != nil || string(b) != "good!!" {
		t.Fatal(e, string(b))
	}
	if _, e = db.Exec("INSERT INTO lifeos_app_policy(app,member,quota_mb) VALUES('toolbox','one',1)"); e != nil {
		t.Fatal(e)
	}
	post("begin", fields{"size": 1 << 20, "name": "too-big.txt", "fingerprint": randomID()}, 413)
	request("GET", "one", "/api/v1/finance/transactions", nil, 200)
}

func TestToolboxPackageRecipeFlow(t *testing.T) {
	r := tbRecipe{Title: "Scans", Steps: []tbStep{{Op: "image_pdf"}, {Op: "pdf_images", Args: map[string]string{"format": "jpg"}}}}
	if err := tbCheckRecipe(&r); err != nil || r.Steps[0].Args["paper"] != "A4" || !tbFind(r.Steps[0].Op).Combine {
		t.Fatalf("image recipe: %+v %v", r, err)
	}
	r.Steps[1] = tbStep{Op: "resize"}
	if err := tbCheckRecipe(&r); err == nil {
		t.Fatal("impossible PDF to image resize accepted")
	}
}
