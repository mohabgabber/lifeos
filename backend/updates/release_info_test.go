package updates

import (
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsInstallerDownload(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "LifeOS-1.63.0-Setup-x64.exe"), []byte("MZsetup"), 0600); err != nil {
		t.Fatal(err)
	}
	s := platform.Server{Releases: root}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/windows", nil)
	req.Header.Set("Range", "bytes=0-1")
	out := httptest.NewRecorder()
	WindowsInstaller(&s, out, req)
	if out.Code != 206 || out.Body.String() != "MZ" ||
		out.Header().Get("Content-Disposition") != `attachment; filename="LifeOS-1.63.0-Setup-x64.exe"` ||
		out.Header().Get("Cache-Control") != "private, no-store" ||
		out.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatal("invalid Windows installer download", out.Code, out.Header())
	}
}

func TestWindowsTracksActivation(t *testing.T) {
	root := t.TempDir()
	write := func(name, data string) {
		if e := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write("LifeOS-1.63.0-Setup-x64.exe", "old")
	write("windows.json", `{"versionName":"2.0.0","sizeBytes":5}`)
	serve := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		WindowsInstaller((&platform.Server{Releases: root}), w, httptest.NewRequest("GET", "/api/v1/windows", nil))
		return w
	}
	if serve().Code == 200 {
		t.Fatal("new manifest must not serve old setup")
	}
	write("LifeOS-2.0.0-Setup-x64.exe", "MZnew")
	if serve().Body.String() != "MZnew" {
		t.Fatal("activated setup unavailable")
	}
	write("windows.json", `{"versionName":"../../x","sizeBytes":5}`)
	if serve().Code == 200 {
		t.Fatal("bad version")
	}
}
