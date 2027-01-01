package updates

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAndroidBlockRelease(t *testing.T) {
	s := &platform.Server{Releases: t.TempDir()}
	data := make([]byte, 2<<20)
	for i := range data {
		data[i] = byte((i*i + 29*i) >> 7)
	}
	path := filepath.Join(s.Releases, "app.apk")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	get := func(query, part string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/app.apk?blocks="+query, nil)
		if part != "" {
			r.Header.Set("Range", part)
		}
		w := httptest.NewRecorder()
		AndroidBlocks(s, w, r)
		if w.Code != status {
			t.Fatalf("%d, expected %d", w.Code, status)
		}
		return w.Body.Bytes()
	}
	get("invalid", "", 400)
	get(strings.Repeat("0", 64), "", 404)
	index := get(hash, "", 200)
	if string(index[:8]) != "LADB0001" || fmt.Sprintf("%x", index[8:40]) != hash {
		t.Fatal("wrong index")
	}
	count := int(binary.BigEndian.Uint32(index[40:44]))
	if len(index) != 44+count*36 || count < 3 {
		t.Fatal("invalid index length")
	}
	bits := make([]byte, (count+7)/8)
	var target bytes.Buffer
	offset := 0
	for i := range count {
		entry := index[44+i*36 : 44+(i+1)*36]
		n := int(binary.BigEndian.Uint32(entry))
		chunk := data[offset : offset+n]
		sum := sha256.Sum256(chunk)
		if !bytes.Equal(sum[:], entry[4:]) {
			t.Fatal("invalid chunk digest")
		}
		if i%2 == 0 {
			bits[i/8] |= 1 << (i % 8)
			target.Write(chunk)
		}
		offset += n
	}
	if offset != len(data) {
		t.Fatal("incomplete source")
	}
	query := hash + "&need=" + base64.RawURLEncoding.EncodeToString(bits)
	if !bytes.Equal(get(query, "", 200), target.Bytes()) {
		t.Fatal("bad packed stream")
	}
	if !bytes.Equal(get(query, "bytes=321-333333", 206), target.Bytes()[321:333334]) {
		t.Fatal("bad resume")
	}
	get(hash+"&need=???", "", 400)
	get(hash+"&need=", "", 400)
	get(hash+"&need="+base64.RawURLEncoding.EncodeToString(make([]byte, len(bits))), "", 400)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new version"), 0600); err != nil {
		t.Fatal(err)
	}
	get(query, "", 404)
	get(fmt.Sprintf("%x", sha256.Sum256([]byte("new version"))), "", 200)
}

func TestAndroidVariant(t *testing.T) {
	s := &platform.Server{Releases: t.TempDir()}
	apk := []byte("arm test")
	if err := os.WriteFile(filepath.Join(s.Releases, "arm64-v8a.apk"), apk, 0600); err != nil {
		t.Fatal(err)
	}
	get := func(abi string, expected int) {
		t.Helper()
		w := httptest.NewRecorder()
		AndroidABI(s, w, httptest.NewRequest("GET", "/api/app.apk?abi="+abi, nil))
		if w.Code != expected {
			t.Fatalf("%s: got %d", abi, w.Code)
		}
		if expected == 200 && (!bytes.Equal(apk, w.Body.Bytes()) || w.Header().Get("Content-Type") != "application/vnd.android.package-archive") {
			t.Fatalf("wrong APK")
		}
	}
	get("arm64-v8a", 404)
	manifest := fmt.Sprintf(`{"architectures":{"arm64-v8a":{"sha256":"%x","url":"/api/app.apk?abi=arm64-v8a","sizeBytes":%d}}}`, sha256.Sum256(apk), len(apk))
	if err := os.WriteFile(filepath.Join(s.Releases, "release.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	get("arm64-v8a", 200)
	get("x86_64", 404)
	get("../release.json", 404)
	if err := os.WriteFile(filepath.Join(s.Releases, "arm64-v8a.apk"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	get("arm64-v8a", 404)
}
