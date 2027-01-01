package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// Exercise historical archives in isolation. The shipping server exposes no
// library endpoints and never needs to rewrite or drop private archives.
func archivedRoutes(routes func(func(string, endpoint))) http.Handler {
	mux := http.NewServeMux()
	routes(func(pattern string, handle endpoint) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			data, err := handle(w, r)
			if err != nil {
				fail(w, err)
			} else if data != nil {
				sendJSON(w, 200, data)
			}
		})
	})
	return mux
}

func TestRetiredLibraryRoutes(t *testing.T) {
	s := &server{}
	h := s.handler()
	for _, app := range []string{"books", "newsroom", "notes", "chess"} {
		if slices.Contains(launcherApps, app) || slices.Contains(continuationApps, app) {
			t.Fatal(app)
		}
		for _, op := range []string{"access", "library", "clip-page", "erase", "package", "issue", "study", "matches", "practice", "arena", "play"} {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("POST", "/api/v1/"+app+"/"+op, nil)
			r.Header.Set("X-Ledger", "1")
			h.ServeHTTP(w, r)
			if w.Code != 404 {
				t.Errorf("%s %d", r.URL.Path, w.Code)
			}
		}
	}
	p := preferences{DefaultApp: "books", AppOrder: []string{"music", "newsroom", "learning"}, Favorites: []string{"books", "music"}}
	p.removeRetiredApps()
	if p.DefaultApp != "home" || !slices.Equal(p.AppOrder, []string{"music", "learning"}) || !slices.Equal(p.Favorites, []string{"music"}) {
		t.Fatal(p)
	}
}
