package backend

import (
	"lifeos/backend/internal/platform"
	"lifeos/backend/updates"
	"net/http"
	"os"
	"path/filepath"
)

// The website has two surfaces. Keep the session check on every downloads
// request, even if an older deployment left application files on disk.
func privateWeb(s *platform.Server) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Cookie")
		var file string
		switch r.URL.Path {
		case "/robots.txt", "/signin.js", "/signin.html":
			file = r.URL.Path[1:]
		case "/":
			file = "signin.html"
			if s.HasSession(r) {
				file = "downloads.html"
			}
		case "/downloads.js", "/lifeos.svg":
			if s.HasSession(r) {
				file = r.URL.Path[1:]
			}
		}
		if file == "" {
			http.NotFound(w, r)
			return
		}
		if file == "downloads.html" {
			page, err := os.ReadFile(filepath.Join(s.Web, file))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "private, no-store")
			if r.Method != http.MethodHead {
				_, _ = w.Write(withSourceNotice(updates.WithServerAddress(page, s.Origin)))
			}
			return
		}
		http.ServeFile(w, r, filepath.Join(s.Web, file))
	})
}
