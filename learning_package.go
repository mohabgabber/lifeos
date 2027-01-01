package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

type learnManifest struct {
	Merge bool `json:"merge,omitempty"`
	packageEnvelope
	Schema   string `json:"schema"`
	Package  string `json:"package_id"`
	Revision int    `json:"revision"`
	Locale   string `json:"locale"`
	Files    []struct {
		Path  string `json:"path"`
		SHA   string `json:"sha256"`
		Bytes int64  `json:"bytes"`
	} `json:"files"`
}
type learnUpload struct {
	Name   string      `json:"name"`
	Header learnHeader `json:"header"`
	Status string      `json:"status"`
}
type learnBundle struct {
	Merge   bool
	Reviews []reviewEvent
	Course  learnCourse
	Mimes   map[string]string
	Files   map[string][]byte
}

func strictData(data []byte, v any) bool {
	if !utf8.Valid(data) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

var coursePath = regexp.MustCompile(`^assets/[a-zA-Z0-9_-]{1,64}\.[a-zA-Z0-9]{1,8}$`)

func learnMime(name string, b []byte, size int64) string {
	ext := strings.ToLower(path.Ext(name))
	mime := http.DetectContentType(b)
	switch ext {
	case ".png", ".jpg", ".jpeg":
		if (mime == "image/png" || mime == "image/jpeg") && validLessonImage(b) {
			return mime
		}
	case ".pdf":
		if bytes.HasPrefix(b, []byte("%PDF-")) {
			return "application/pdf"
		}
	case ".mp3", ".m4a", ".aac", ".ogg", ".wav", ".flac":
		_, m := inspectAudio(b, size)
		return m
	case ".mp4", ".m4v":
		if len(b) > 16 && string(b[4:8]) == "ftyp" {
			return "video/mp4"
		}
	case ".webm":
		if mime == "video/webm" {
			return mime
		}
	}
	return ""
}
func learnUnpack(blob []byte) (learnBundle, error) { return unpackCourse(blob, false) }
func unpackCourse(blob []byte, universal bool) (learnBundle, error) {
	b := learnBundle{Mimes: map[string]string{}, Files: map[string][]byte{}}
	z, e := zip.NewReader(bytes.NewReader(blob), int64(len(blob)))
	if e != nil || len(z.File) < 2 || len(z.File) > 4098 {
		return b, bad("Include manifest.json, course.json and up to 4096 attachments")
	}
	var manifest *zip.File
	var total uint64
	entries := map[string][]byte{}
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			manifest = f
		}
		limit := uint64(128 << 20)
		if f.Name == "manifest.json" {
			limit = 512 << 10
		} else if f.Name == "course.json" {
			limit = 12 << 20
		} else if !coursePath.MatchString(f.Name) {
			return b, bad("Invalid asset path")
		}
		if f.UncompressedSize64 > limit {
			return b, bad(fmt.Sprintf("%s exceeds its %d KiB expanded limit", f.Name, limit>>10))
		}
		if !f.Mode().IsRegular() || f.Flags&1 != 0 || entries[f.Name] != nil || f.UncompressedSize64 == 0 || f.UncompressedSize64 > 200*(1+f.CompressedSize64) {
			return b, bad("Invalid or repeated package entry")
		}
		total += f.UncompressedSize64
		if total > 256<<20 {
			return b, bad("Expanded course must fit in 256 MiB")
		}
		r, err := f.Open()
		if err != nil {
			return b, bad("Unreadable package entry")
		}
		raw, err := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
		r.Close()
		if err != nil || uint64(len(raw)) != f.UncompressedSize64 {
			return b, bad("A package entry failed its integrity check")
		}
		entries[f.Name] = raw
	}
	var m learnManifest
	if !strictData(entries["manifest.json"], &m) || universal && m.Destination == nil || m.Destination != nil && (!storedPackageHeader(bytes.NewReader(blob), manifest) || !unambiguousManifest(entries["manifest.json"])) || !m.compatible("course") || m.Schema != "lifeos.course/1" || len(m.Files) != len(entries)-1 || !strictData(entries["course.json"], &b.Course) || m.Package != b.Course.Package || m.Revision != b.Course.Revision {
		return b, bad("Check the manifest, course schema, package ID and revision")
	}
	delete(entries, "manifest.json")
	for _, entry := range m.Files {
		raw, ok := entries[entry.Path]
		if !ok || int64(len(raw)) != entry.Bytes || entry.SHA != fmt.Sprintf("%x", sha256.Sum256(raw)) {
			return b, bad("Check the manifest size and SHA-256 for each file")
		}
		delete(entries, entry.Path)
		if entry.Path == "course.json" {
			continue
		}
		mime := learnMime(entry.Path, raw, int64(len(raw)))
		if mime == "" {
			return b, bad("Unsupported lesson asset. Use PDF, PNG, JPEG, audio or MP4/WebM.")
		}
		b.Files[entry.Path] = raw
		b.Mimes[entry.Path] = mime
	}
	b.Merge = m.Merge
	return b, b.Course.validate(b.Mimes)
}
func courseUpload(a appRequest, f appFile, name string) (learnBundle, string, error) {
	b := learnBundle{Mimes: map[string]string{}}
	ext := strings.ToLower(path.Ext(name))
	limit := 1 << 20
	switch ext {
	case ".lifeos", ".lifeos-course", ".zip":
		limit = 192 << 20
	case ".apkg":
		limit = 64 << 20
	case ".json", ".txt", ".md":
		limit = 12 << 20
	}
	if f.Size > int64(limit) && limit != 1<<20 {
		return b, "", bad("Choose a course up to 192 MiB, Anki up to 64 MiB or JSON up to 12 MiB")
	}
	raw, sum, e := a.inspectFile(f, limit)
	if e != nil {
		return b, sum, e
	}
	if ext == ".apkg" {
		b, e = unpackAnki(a.ctx, raw, name, sum)
		return b, sum, e
	}
	if ext == ".lifeos" || ext == ".lifeos-course" || ext == ".zip" {
		b, e = unpackCourse(raw, ext == ".lifeos")
		return b, sum, e
	}
	if ext == ".json" {
		if !strictData(raw, &b.Course) {
			return b, sum, bad("Check the course JSON structure")
		}
	} else {
		title := strings.TrimSpace(strings.TrimSuffix(path.Base(name), path.Ext(name)))
		l := learnLesson{ID: "lesson", Title: title, Section: "Lessons"}
		if ext == ".txt" || ext == ".md" {
			if !utf8.Valid(raw) || bytes.Contains(raw, []byte{0}) {
				return b, sum, bad("Choose UTF-8 text")
			}
			l.Text = string(raw)
		} else {
			mime := learnMime(name, raw, f.Size)
			if mime == "" {
				return b, sum, bad("Choose a PDF, slides exported to PDF, JPEG, PNG, audio, video, text or course package")
			}
			l.File = "original"
			b.Mimes[l.File] = mime
		}
		b.Course = learnCourse{Package: "file-" + sum, Revision: 1, Title: title, Lessons: []learnLesson{l}}
	}
	return b, sum, b.Course.validate(b.Mimes)
}
