package toolbox

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	toolboxmodel "lifeos/backend/toolbox/model"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestToolboxQueue(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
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
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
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
	post := func(name string, p platform.Fields, status int) platform.Fields {
		t.Helper()
		w := request("POST", "one", "/api/v1/toolbox/"+name, p, status)
		var out platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	ids := []string{}
	for _, txt := range []string{"good", "bad"} {
		meta := platform.Fields{"name": "item.txt", "size": len(txt), "fingerprint": platform.RandomID()}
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
		ids = append(ids, post("finish", platform.Fields{"id": id}, 200)["id"].(string))
	}
	request("POST", "two", "/api/v1/toolbox/stream", platform.Fields{"id": ids[0], "slot": "original"}, 404)
	recipe := platform.Fields{"files": ids, "recipe": toolboxmodel.TbRecipe{Title: "Repeat", Steps: []toolboxmodel.TbStep{{Op: "rename"}, {Op: "rename"}}}}
	post("plan", recipe, 200)
	job := post("run", recipe, 200)["id"].(string)
	action := platform.Fields{"id": job}
	post("pause", action, 200)
	if toolboxmodel.TbProcess(&s, t.Context()) {
		t.Fatal("ran while paused")
	}
	post("resume", action, 200)
	finished := make(chan bool, 1)
	go func() { finished <- toolboxmodel.TbProcess(&s, t.Context()) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker unavailable")
	}
	request("GET", "one", "/api/v1/finance/transactions", nil, 200)
	gate <- struct{}{}
	if !<-finished || !toolboxmodel.TbProcess(&s, t.Context()) || !toolboxmodel.TbProcess(&s, t.Context()) {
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
	if !toolboxmodel.TbProcess(&s, t.Context()) || !toolboxmodel.TbProcess(&s, t.Context()) || calls.Load() != 5 {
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
	post("begin", platform.Fields{"size": 1 << 20, "name": "too-big.txt", "fingerprint": platform.RandomID()}, 413)
	request("GET", "one", "/api/v1/finance/transactions", nil, 200)
}
