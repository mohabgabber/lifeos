package updates

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContentCatalog(t *testing.T) {
	read := func(name, query, tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/content/"+name+query, nil)
		r.SetPathValue("pack", name)
		r.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		serveContentPack(w, r)
		return w
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/content/catalog", nil)
	w := httptest.NewRecorder()
	ContentPack((&platform.Server{}), w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated catalog %d", w.Code)
	}
	var meta struct {
		Schema int
		Packs  map[string]struct {
			SHA256, Source string
			Bytes          int
		}
	}
	if err := json.Unmarshal(read("catalog", "", "").Body.Bytes(), &meta); err != nil || meta.Schema != 1 || len(meta.Packs) < 4 {
		t.Fatal(err)
	}
	for _, id := range []string{"notes", "history", "games", "icon-hobbies", "field-notes-v1"} {
		if _, ok := meta.Packs[id]; !ok {
			t.Errorf("missing %s", id)
		}
	}
	for id, p := range meta.Packs {
		got := read(id, "?v="+p.SHA256, "")
		if got.Code != 200 || p.Bytes < 1 || p.Bytes > 1024*1024 || p.Bytes != got.Body.Len() || platform.Digest(got.Body.String()) != p.SHA256 || len(p.Source) != 64 {
			t.Fatalf("bad content metadata for %s", id)
		}
		tag := got.Header().Get("ETag")
		if tag != `"`+p.SHA256+`"` || read(id, "", tag).Code != 304 {
			t.Errorf("incorrect revalidation of %s", id)
		}
		if read(id, "?v=previous", "").Code != 409 {
			t.Errorf("stale content served for %s", id)
		}
		if id == "games" {
			var data map[string]json.RawMessage
			if json.Unmarshal(got.Body.Bytes(), &data) != nil || len(data) != 2 || data["words"] == nil || data["atlasPractice"] == nil {
				t.Fatal("unexpected game payload")
			}
		} else if (id == "history" || id == "notes") && !json.Valid(got.Body.Bytes()) {
			t.Fatal(id)
		}
	}
	for _, name := range []string{"rules.js", "arena.js", "atlas.svg", "../main.go", "../../", "config"} {
		if read(name, "", "").Code != 404 {
			t.Errorf("unexpected downloadable pack %s", name)
		}
	}
}
