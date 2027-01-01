//go:build ignore

// Usage: go run backend/tools/pack-course.go backend/contracts/course/example path/to/example.lifeos-course
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	if len(os.Args) != 3 {
		panic("Specify course folder and output file")
	}
	root := os.Args[1]
	b, e := os.ReadFile(filepath.Join(root, "course.json"))
	must(e)
	var c map[string]any
	must(json.Unmarshal(b, &c))
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	names := []string{"course.json"}
	assets, e := filepath.Glob(filepath.Join(root, "assets", "*"))
	must(e)
	sort.Strings(assets)
	for _, p := range assets {
		info, e := os.Lstat(p)
		must(e)
		if !info.Mode().IsRegular() {
			panic("Regular media files only")
		}
		names = append(names, "assets/"+filepath.Base(p))
	}
	var files []map[string]any
	put := func(name string, b []byte) {
		w, e := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		must(e)
		_, e = w.Write(b)
		must(e)
	}
	for _, name := range names {
		raw, e := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		must(e)
		put(name, raw)
		files = append(files, map[string]any{"path": name, "bytes": len(raw), "sha256": fmt.Sprintf("%x", sha256.Sum256(raw))})
	}
	m, e := json.Marshal(map[string]any{"schema": "lifeos.course/1", "package_id": c["package_id"], "revision": c["revision"], "files": files})
	must(e)
	put("manifest.json", m)
	must(z.Close())
	must(os.WriteFile(os.Args[2], buf.Bytes(), 0600))
}
