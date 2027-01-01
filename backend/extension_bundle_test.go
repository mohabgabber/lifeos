package backend

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"testing"
)

// Package the identical archive delivered by the authenticated download portal.
func TestReleaseExtensionBundle(t *testing.T) {
	raw, err := dailyExtensionZip()
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(r.File) != 5 {
		t.Fatal("invalid companion archive", err)
	}
	f, err := r.Open("picker.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	page, err := io.ReadAll(f)
	if err != nil || !bytes.Contains(page, []byte("License and credits")) {
		t.Fatal("companion lacks license", err)
	}
	if os.Getenv("LIFEOS_PACKAGE_COMPANION") == "1" {
		link := sourceTree(publishedRepository, revision)
		if link == "" || !bytes.Contains(page, []byte(link)) {
			t.Fatal("companion lacks public source")
		}
		if err := os.WriteFile("LifeOS-Browser.zip", raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
