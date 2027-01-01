package packages

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"unicode/utf8"
)

type PackageEnvelope struct {
	Format        string `json:"format,omitempty"`
	FormatVersion string `json:"format_version,omitempty"`
	Destination   *struct {
		App    string `json:"app"`
		Module string `json:"module"`
	} `json:"destination,omitempty"`
}

func (e PackageEnvelope) Compatible(module string) bool {
	if e.Destination == nil {
		return e.Format == "" && e.FormatVersion == ""
	}
	return e.Format == "lifeos" && e.FormatVersion == "2.0" && e.Destination.App == "academy" && e.Destination.Module == module
}

// The clients route a package using its first local ZIP header. Match that
// header to the directory entry consumed by the server, including offset and CRC.
func StoredPackageHeader(reader io.ReaderAt, f *zip.File) bool {
	if f == nil || f.Name != "manifest.json" || !f.Mode().IsRegular() || f.Method != zip.Store || f.Flags&9 != 0 || f.UncompressedSize64 == 0 || f.UncompressedSize64 > 512<<10 || f.UncompressedSize64 != f.CompressedSize64 {
		return false
	}
	off, err := f.DataOffset()
	if err != nil || off != 43 {
		return false
	}
	var h [43]byte
	if n, err := reader.ReadAt(h[:], 0); err != nil || n != len(h) {
		return false
	}
	le := binary.LittleEndian
	return le.Uint32(h[:]) == 0x04034b50 && le.Uint16(h[6:]) == f.Flags && le.Uint16(h[8:]) == f.Method && le.Uint32(h[14:]) == f.CRC32 && le.Uint32(h[18:]) == uint32(f.CompressedSize64) && le.Uint32(h[22:]) == uint32(f.UncompressedSize64) && le.Uint16(h[26:]) == 13 && le.Uint16(h[28:]) == 0 && string(h[30:]) == f.Name
}

// Duplicate names can produce different destination and revision decisions in
// JSON.parse and encoding/json, which merges repeated objects and folds case.
func UnambiguousManifest(raw []byte) bool {
	if !utf8.Valid(raw) || len(raw) > 512<<10 {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var walk func(int) bool
	walk = func(depth int) bool {
		if depth > 64 {
			return false
		}
		token, err := dec.Token()
		if err != nil {
			return false
		}
		switch token {
		case json.Delim('{'):
			names := map[string]bool{}
			for dec.More() {
				k, err := dec.Token()
				name, ok := k.(string)
				key := strings.ToLower(name)
				if err != nil || !ok || names[key] || !walk(depth+1) {
					return false
				}
				names[key] = true
			}
			end, err := dec.Token()
			return err == nil && end == json.Delim('}')
		case json.Delim('['):
			for dec.More() {
				if !walk(depth + 1) {
					return false
				}
			}
			end, err := dec.Token()
			return err == nil && end == json.Delim(']')
		default:
			return depth > 0
		}
	}
	if !walk(0) {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

// Verify the exact saved prefix rather than trusting a filename and the first
// MiB. beginFile scopes the upload to the current member, app and slot.
func PackageBegin(a platform.AppRequest, f platform.AppFile, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	out := platform.Fields{"id": f.ID, "item": f.Item, "chunkBytes": platform.AppChunk, "received": f.Received}
	if f.Received > 0 {
		hashes := []string{}
		for n := int64(0); n < f.Received; n += platform.AppChunk {
			part, e := a.ReadFilePart(f, n/platform.AppChunk)
			if e != nil {
				return nil, e
			}
			hashes = append(hashes, fmt.Sprintf("%x", sha256.Sum256(part)))
		}
		out["savedParts"] = hashes
	}
	return out, nil
}

// Show the status of private imports only after checking access to their
// destination. Keep document titles, names and passages out of Settings.
func PackageHistory(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	tx, err := s.Db.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	history := []platform.Fields{}
	for _, module := range []string{"projects", "research", "learning", "markets", "daily", "toolbox", "finance", "cinema", "music", "shield"} {
		grant, err := packageSession(s, r.Context(), tx, r, module)
		if p, ok := err.(platform.Problem); ok && (p.Code == 403 || p.Code == 423) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if grant.Check() != nil {
			continue
		}
		a := platform.AppRequest{Ctx: r.Context(), Tx: tx, AppSession: grant}
		rows, err := tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND ((i.app IN ('research','learning') AND i.kind IN ('archive','course','upload')) OR i.kind='package-receipt') ORDER BY i.changed DESC LIMIT 50", module, a.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			x, err := a.ReadItem(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			var b struct {
				Status   string
				Revision int
				Header   struct{ Revision int }
			}
			if err = json.Unmarshal(x.Data, &b); err != nil {
				rows.Close()
				return nil, err
			}
			if x.Kind == "upload" {
				b.Revision = b.Header.Revision
			}
			if x.Kind == "course" {
				b.Status = "Published"
			}
			history = append(history, platform.Fields{"app": module, "status": b.Status, "revision": b.Revision, "changed": x.Changed})
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if err = grant.Check(); err != nil {
			return nil, err
		}
	}
	return platform.Fields{"items": history}, nil
}
