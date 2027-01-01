package workspace

import (
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateSiteIndexing(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"downloads.html", "downloads.js", "signin.html", "signin.js", "lifeos.svg", "robots.txt"} {
		source := filepath.Join("../../../web", name)
		b, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	api := backend.Handler((&platform.Server{Web: root, Releases: t.TempDir()}))
	const human = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/132.0 Safari/537.36"
	get := func(path, ua string, status int) string {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Errorf("%s: expected %d, got %d", path, status, w.Code)
		}
		rules := w.Header().Get("X-Robots-Tag")
		for _, directive := range []string{"noindex", "nofollow", "noarchive", "nosnippet", "noimageindex"} {
			if !strings.Contains(rules, directive) {
				t.Errorf("missing %s on %s", directive, path)
			}
		}
		return w.Body.String()
	}
	// Retired browser-only redirects must remain unreachable.
	get("/drive-return.html", human, 404)
	get("/drive-return.js", human, 404)
	get("/drive-return.json", human, 404)
	// Keep the sign-in rate-limit boundary independent of the redirect requests.
	api = backend.Handler((&platform.Server{Web: root, Releases: t.TempDir()}))
	body := get("/", human, 200)
	if !strings.Contains(strings.Join(strings.Fields(body), " "), `name="robots" content="noindex`) || !strings.Contains(body, "<title>Sign in</title>") {
		t.Fatal("missing neutral sign in")
	}
	for _, term := range []string{"lifeos", "finance", "ledger", "forgot", "reset", "download", "/assets", "household"} {
		if strings.Contains(strings.ToLower(body), term) {
			t.Errorf("public page reveals %s", term)
		}
	}
	if strings.TrimSpace(get("/robots.txt", "Googlebot", 200)) != "User-agent: *\nDisallow: /" {
		t.Fatal("crawler exclusions")
	}
	for _, ua := range []string{"", "Googlebot", "Mozilla/5.0 (compatible; bingbot/2.0)", human + " GPTBot/1.0", "curl/8.2", human + " HeadlessChrome/140"} {
		if get("/", ua, 403) != "" {
			t.Error("crawler read page")
		}
	}
	for _, path := range []string{"/downloads.html", "/downloads.js", "/index.html", "/manifest.webmanifest", "/install-192.png", "/install-512.png", "/media-worker.js", "/favicon.ico", "/lifeos.svg", "/apple-touch-icon.png", "/assets/", "/assets/bundle.js", "/api/app.apk", "/api/missing", "/missing"} {
		get(path, human, 404)
	}
	// The page and the unsuccessful APK request used two of this peer's 90 reads.
	for range 88 {
		get("/signin.js", human, 200)
	}
	get("/", human, 429)
}

func TestPrivateAssetsRequireSession(t *testing.T) {
	s := platform.Server{Db: integrationfixtures.FinanceTestDatabase(t), Web: "../../../web"}
	api := backend.Handler(&s)
	for _, path := range []string{"/", "/downloads.js", "/lifeos.svg", "/index.html", "/downloads.html", "/assets/main.js", "/assets/careersKernel.html", "/manifest.webmanifest", "/media-worker.js", "/install-192.png", "/install-512.png", "/drive-return.html", "/assets/article-reader.js", "/assets/narrationWorker-test.js"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Cookie", "ledger=one")
		req.Header.Set("User-Agent", "Mozilla/5.0")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		want := 404
		if path == "/" || path == "/downloads.js" || path == "/lifeos.svg" {
			want = 200
		}
		cache := "no-store"
		if path == "/" {
			cache = "private, no-store"
		}
		if w.Code != want || w.Header().Get("Cache-Control") != cache {
			t.Errorf("%s returned %d (%q), expected %d (%q)", path, w.Code, w.Header().Get("Cache-Control"), want, cache)
		}
		if path != "/" {
			continue
		}
		body := w.Body.String()
		if strings.Count(body, "<a ") != 3 || strings.Contains(body, "/assets/") || strings.Contains(body, "manifest.webmanifest") {
			t.Error("unexpected application shell")
		}
		for _, link := range []string{"/api/v1/windows", "/api/app.apk", "/api/v1/daily/extension.zip"} {
			if !strings.Contains(body, `href="`+link+`"`) {
				t.Errorf("missing download %s", link)
			}
		}
	}
}
