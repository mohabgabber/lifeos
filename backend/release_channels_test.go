package backend

import (
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSeparateReleaseChannels(t *testing.T) {
	dir := t.TempDir()
	s := &platform.Server{Releases: dir}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		release(s, w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	put := func(name, v string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("release.json", `{"versionCode":40}`)
	put("app.apk", "stable apk")
	if w := get("/api/release?channel=beta"); w.Code != 404 {
		t.Fatal("Beta fell back to stable", w.Code)
	}
	put("beta/release.json", `{"versionCode":41,"channel":"beta"}`)
	put("beta/app.apk", "beta apk")
	for _, test := range []struct {
		q, match string
		code     int
	}{
		{"/api/release", `"channel":"stable"`, 200},
		{"/api/release?channel=beta", `"channel":"beta"`, 200},
		{"/api/app.apk?channel=beta", "beta apk", 200},
		{"/api/app.apk", "stable apk", 200},
		{"/api/app.apk?channel=dev", "", 400},
		{"/api/app.apk?channel=beta&channel=stable", "", 400},
	} {
		if w := get(test.q); w.Code != test.code || !strings.Contains(w.Body.String(), test.match) {
			t.Errorf("%v %v", test.q, w.Code)
		}
	}
	put("beta/release.json", `{"versionCode":40,"channel":"stable"}`)
	if w := get("/api/release?channel=beta"); w.Code != 404 {
		t.Fatal("mislabeled beta manifest accepted")
	}
	if s.Releases != dir {
		t.Fatal("request changed the shared release root")
	}
}

func TestReleaseDirectoryFollowsServerRollback(t *testing.T) {
	dir := t.TempDir()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, rev := range []string{a, b} {
		expected := filepath.Join(dir, "versions", rev, "stable")
		if err := os.MkdirAll(expected, 0700); err != nil {
			t.Fatal(err)
		}
		if got, err := releaseDirectory(dir, "stable", rev); err != nil || got != expected {
			t.Fatal(got, err)
		}
	}
	pointer := filepath.Join(dir, "beta.current")
	if err := os.WriteFile(pointer, []byte(b), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := releaseDirectory(dir, "beta", a); err != nil || got != filepath.Join(dir, "versions", b, "beta") {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(pointer, []byte("../stable"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := releaseDirectory(dir, "beta", a); err == nil {
		t.Fatal("accepted invalid beta pointer")
	}
}
