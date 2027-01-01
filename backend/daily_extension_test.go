package backend

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"lifeos/backend/extension"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
)

func TestDailyExtensionDownload(t *testing.T) {
	data, err := dailyExtensionZip()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 5 {
		t.Fatal("invalid archive", err)
	}
	for _, f := range z.File {
		src, err := extension.Companion.ReadFile("daily/" + f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "picker.html" {
			src = withSourceNotice(src)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil || !bytes.Equal(b, src) {
			t.Fatal("archive mismatch", f.Name)
		}
	}
	var s platform.Server
	w := httptest.NewRecorder()
	companionVersion(w, httptest.NewRequest("GET", "/api/v1/daily/extension-version", nil))
	var meta struct {
		Version, SHA256                 string
		MinimumProtocol, Protocol, Size int
	}
	if json.Unmarshal(w.Body.Bytes(), &meta) != nil || meta.Version == "" || meta.SHA256 != platform.Digest(string(data)) || meta.Size != len(data) || meta.MinimumProtocol > 1 || meta.Protocol < 2 {
		t.Fatal("invalid browser companion metadata")
	}
	w = httptest.NewRecorder()
	dailyExtension(&s, w, httptest.NewRequest("GET", "/api/v1/daily/extension.zip", nil))
	if w.Code != 401 {
		t.Fatal("expected a session requirement", w.Code)
	}
}
