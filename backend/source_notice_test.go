package backend

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestSourceNotice(t *testing.T) {
	repo := "https://github.com/example/lifeos"
	commit := strings.Repeat("a", 40)
	want := repo + "/tree/" + commit
	if sourceTree(repo+"/", commit) != want || sourceTree(repo, "main") != "" || sourceTree(repo, "local") != "" {
		t.Fatal("source must refer to an exact revision")
	}
	for _, invalid := range []string{"", "http://github.com/example/lifeos", "https://secret@example.org/team/app", "https://example.org/team/app.git", "https://example.org/team/name?token=private", repo + "#fragment", repo + "\">"} {
		if sourceTree(invalid, commit) != "" {
			t.Errorf("accepted %q", invalid)
		}
	}
	prev, original := revision, publishedRepository
	defer func() { revision, publishedRepository = prev, original }()
	revision, publishedRepository = commit, ""
	t.Setenv("LIFEOS_SOURCE_REPOSITORY", "")
	if bytes.Contains(withSourceNotice([]byte("<!-- lifeos-source -->")), []byte("href=")) {
		t.Fatal("unexpected link in local build")
	}
	t.Setenv("LIFEOS_SOURCE_REPOSITORY", repo)
	page, err := os.ReadFile("../web/downloads.html")
	if err != nil {
		t.Fatal(err)
	}
	check := func(page []byte) {
		for _, marker := range []string{want, "Copyright owner: Mohab Gabber", "LifeOS Noncommercial Public Source License 1.0", "7. Warranty"} {
			if !bytes.Contains(page, []byte(marker)) {
				t.Errorf("missing %q", marker)
			}
		}
	}
	check(withSourceNotice(page))
	publishedRepository = repo
	t.Setenv("LIFEOS_SOURCE_REPOSITORY", "https://example.org/owner/override")
	pkg, err := dailyExtensionZip()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := zr.Open("picker.html")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	b, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	check(b)
}
