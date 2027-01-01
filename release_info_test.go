package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsInstallerDownload(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "LifeOS-1.63.0-Setup-x64.exe"), []byte("MZsetup"), 0600); err != nil {
		t.Fatal(err)
	}
	s := server{releases: root}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/windows", nil)
	req.Header.Set("Range", "bytes=0-1")
	out := httptest.NewRecorder()
	s.windowsInstaller(out, req)
	if out.Code != 206 || out.Body.String() != "MZ" ||
		out.Header().Get("Content-Disposition") != `attachment; filename="LifeOS-1.63.0-Setup-x64.exe"` ||
		out.Header().Get("Cache-Control") != "private, no-store" ||
		out.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatal("invalid Windows installer download", out.Code, out.Header())
	}
}

type releaseRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (r *releaseRecorder) SetWriteDeadline(at time.Time) error {
	r.deadlines = append(r.deadlines, at)
	return nil
}
func TestReleaseByteRangesAndDeadline(t *testing.T) {
	root := t.TempDir()
	payload := bytes.Repeat([]byte("abcdefg"), 90000)
	if err := os.WriteFile(filepath.Join(root, "app.apk"), payload, 0600); err != nil {
		t.Fatal(err)
	}
	s := server{releases: root}
	req := httptest.NewRequest(http.MethodGet, "/api/app.apk", nil)
	req.Header.Set("Range", "bytes=707-30999")
	out := &releaseRecorder{ResponseRecorder: httptest.NewRecorder()}
	s.release(out, req)
	if out.Code != 206 || !bytes.Equal(out.Body.Bytes(), payload[707:31000]) || out.Header().Get("Content-Range") != "bytes 707-30999/630000" {
		t.Fatal("partial release", out.Code)
	}
	if len(out.deadlines) != 1 || time.Until(out.deadlines[0]) < 85*time.Second {
		t.Fatal("missing transfer deadline")
	}
	w := &releaseWriter{ResponseWriter: out, renew: time.Now().Add(-time.Second)}
	for i := 0; i < 2; i++ {
		if _, e := w.Write([]byte("part")); e != nil {
			t.Fatal(e)
		}
	}
	if len(out.deadlines) != 2 {
		t.Fatal("deadline not renewed on progress")
	}
	req.Header.Set("Range", "bytes=700000-")
	bad := httptest.NewRecorder()
	s.release(bad, req)
	if bad.Code != 416 {
		t.Fatal("unsatisfiable range accepted")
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
		(&server{releases: root}).windowsInstaller(w, httptest.NewRequest("GET", "/api/v1/windows", nil))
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
