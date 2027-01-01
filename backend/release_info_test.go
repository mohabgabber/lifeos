package backend

import (
	"bytes"
	"lifeos/backend/internal/platform"
	"lifeos/backend/updates"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
	s := platform.Server{Releases: root}
	req := httptest.NewRequest(http.MethodGet, "/api/app.apk", nil)
	req.Header.Set("Range", "bytes=707-30999")
	out := &releaseRecorder{ResponseRecorder: httptest.NewRecorder()}
	release(&s, out, req)
	if out.Code != 206 || !bytes.Equal(out.Body.Bytes(), payload[707:31000]) || out.Header().Get("Content-Range") != "bytes 707-30999/630000" {
		t.Fatal("partial release", out.Code)
	}
	if len(out.deadlines) != 1 || time.Until(out.deadlines[0]) < 85*time.Second {
		t.Fatal("missing transfer deadline")
	}
	w := &updates.ReleaseWriter{ResponseWriter: out, Renew: time.Now().Add(-time.Second)}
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
	release(&s, bad, req)
	if bad.Code != 416 {
		t.Fatal("unsatisfiable range accepted")
	}
}
