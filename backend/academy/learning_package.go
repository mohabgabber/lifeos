package academy

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"lifeos/backend/packages"
	systemmodel "lifeos/backend/system/model"
	"net/http"
	"path"
	"strings"
	"unicode/utf8"
)

type learnManifest struct {
	Merge bool `json:"merge,omitempty"`
	packages.PackageEnvelope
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

func learnMime(name string, b []byte, size int64) string {
	ext := strings.ToLower(path.Ext(name))
	mime := http.DetectContentType(b)
	switch ext {
	case ".png", ".jpg", ".jpeg":
		if (mime == "image/png" || mime == "image/jpeg") && systemmodel.ValidLessonImage(b) {
			return mime
		}
	case ".pdf":
		if bytes.HasPrefix(b, []byte("%PDF-")) {
			return "application/pdf"
		}
	case ".mp3", ".m4a", ".aac", ".ogg", ".wav", ".flac":
		_, m := musicmodel.InspectAudio(b, size)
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

func LearnUnpack(blob []byte) (academymodel.LearnBundle, error) { return UnpackCourse(blob, false) }

func UnpackCourse(blob []byte, universal bool) (academymodel.LearnBundle, error) {
	b := academymodel.LearnBundle{Mimes: map[string]string{}, Files: map[string][]byte{}}
	z, e := zip.NewReader(bytes.NewReader(blob), int64(len(blob)))
	if e != nil || len(z.File) < 2 || len(z.File) > 4098 {
		return b, platform.Bad("Include manifest.json, course.json and up to 4096 attachments")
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
		} else if !academymodel.CoursePath.MatchString(f.Name) {
			return b, platform.Bad("Invalid asset path")
		}
		if f.UncompressedSize64 > limit {
			return b, platform.Bad(fmt.Sprintf("%s exceeds its %d KiB expanded limit", f.Name, limit>>10))
		}
		if !f.Mode().IsRegular() || f.Flags&1 != 0 || entries[f.Name] != nil || f.UncompressedSize64 == 0 || f.UncompressedSize64 > 200*(1+f.CompressedSize64) {
			return b, platform.Bad("Invalid or repeated package entry")
		}
		total += f.UncompressedSize64
		if total > 256<<20 {
			return b, platform.Bad("Expanded course must fit in 256 MiB")
		}
		r, err := f.Open()
		if err != nil {
			return b, platform.Bad("Unreadable package entry")
		}
		raw, err := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
		r.Close()
		if err != nil || uint64(len(raw)) != f.UncompressedSize64 {
			return b, platform.Bad("A package entry failed its integrity check")
		}
		entries[f.Name] = raw
	}
	var m learnManifest
	if !academymodel.StrictData(entries["manifest.json"], &m) || universal && m.Destination == nil || m.Destination != nil && (!packages.StoredPackageHeader(bytes.NewReader(blob), manifest) || !packages.UnambiguousManifest(entries["manifest.json"])) || !m.Compatible("course") || m.Schema != "lifeos.course/1" || len(m.Files) != len(entries)-1 || !academymodel.StrictData(entries["course.json"], &b.Course) || m.Package != b.Course.Package || m.Revision != b.Course.Revision {
		return b, platform.Bad("Check the manifest, course schema, package ID and revision")
	}
	delete(entries, "manifest.json")
	for _, entry := range m.Files {
		raw, ok := entries[entry.Path]
		if !ok || int64(len(raw)) != entry.Bytes || entry.SHA != fmt.Sprintf("%x", sha256.Sum256(raw)) {
			return b, platform.Bad("Check the manifest size and SHA-256 for each file")
		}
		delete(entries, entry.Path)
		if entry.Path == "course.json" {
			continue
		}
		mime := learnMime(entry.Path, raw, int64(len(raw)))
		if mime == "" {
			return b, platform.Bad("Unsupported lesson asset. Use PDF, PNG, JPEG, audio or MP4/WebM.")
		}
		b.Files[entry.Path] = raw
		b.Mimes[entry.Path] = mime
	}
	b.Merge = m.Merge
	return b, b.Course.Validate(b.Mimes)
}

func courseUpload(a platform.AppRequest, f platform.AppFile, name string) (academymodel.LearnBundle, string, error) {
	b := academymodel.LearnBundle{Mimes: map[string]string{}}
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
		return b, "", platform.Bad("Choose a course up to 192 MiB, Anki up to 64 MiB or JSON up to 12 MiB")
	}
	raw, sum, e := a.InspectFile(f, limit)
	if e != nil {
		return b, sum, e
	}
	if ext == ".apkg" {
		b, e = unpackAnki(a.Ctx, raw, name, sum)
		return b, sum, e
	}
	if ext == ".lifeos" || ext == ".lifeos-course" || ext == ".zip" {
		b, e = UnpackCourse(raw, ext == ".lifeos")
		return b, sum, e
	}
	if ext == ".json" {
		if !academymodel.StrictData(raw, &b.Course) {
			return b, sum, platform.Bad("Check the course JSON structure")
		}
	} else {
		title := strings.TrimSpace(strings.TrimSuffix(path.Base(name), path.Ext(name)))
		l := academymodel.LearnLesson{ID: "lesson", Title: title, Section: "Lessons"}
		if ext == ".txt" || ext == ".md" {
			if !utf8.Valid(raw) || bytes.Contains(raw, []byte{0}) {
				return b, sum, platform.Bad("Choose UTF-8 text")
			}
			l.Text = string(raw)
		} else {
			mime := learnMime(name, raw, f.Size)
			if mime == "" {
				return b, sum, platform.Bad("Choose a PDF, slides exported to PDF, JPEG, PNG, audio, video, text or course package")
			}
			l.File = "original"
			b.Mimes[l.File] = mime
		}
		b.Course = academymodel.LearnCourse{Package: "file-" + sum, Revision: 1, Title: title, Lessons: []academymodel.LearnLesson{l}}
	}
	return b, sum, b.Course.Validate(b.Mimes)
}
