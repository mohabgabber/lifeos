package backend

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"lifeos/backend/updates"
	"os"
	"strings"
	"testing"
)

func TestPortalServerAddress(t *testing.T) {
	page, err := os.ReadFile("../web/downloads.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "http://plain.test", "https://test/path", "https://user@test", "https://test?ticket=secret", "https://test#secret"} {
		if !bytes.Equal(page, updates.WithServerAddress(page, s)) {
			t.Fatalf("unexpected QR for %s", s)
		}
	}
	const url = "https://family.example.org:9443"
	out := string(updates.WithServerAddress(page, url))
	_, img, ok := strings.Cut(out, "QR code for this server")
	if !ok || !strings.Contains(out, url) {
		t.Fatal("missing connection panel")
	}
	_, img, _ = strings.Cut(img, "base64,")
	img, _, _ = strings.Cut(img, `"`)
	data, err := base64.StdEncoding.DecodeString(img)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
}
