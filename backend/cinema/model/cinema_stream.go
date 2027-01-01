package model

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func CinemaPart(owner string, hidden bool, id string, n int64, src []byte, encrypt bool) ([]byte, error) {
	return CinemaCrypt(owner, hidden, "part/"+id+"/"+strconv.FormatInt(n, 10), src, encrypt)
}

func CinemaWrite(ctx context.Context, tx *sql.Tx, a CinemaActor, id string, offset int64, part []byte) (any, error) {
	var size, received int64
	err := tx.QueryRowContext(ctx, `SELECT bytes,received FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND id=$3 AND state='pending' FOR UPDATE`, a.ID, a.Hidden(), id).Scan(&size, &received)
	if err != nil {
		return nil, err
	}
	if offset != received {
		return nil, platform.Problem{Code: 409, Text: "Resume the upload from the server position"}
	}
	if int64(len(part)) != min(size-offset, int64(CinemaChunk)) {
		return nil, platform.Bad("Check the part length")
	}
	n := offset / CinemaChunk
	ciphertext, err := CinemaPart(a.ID, a.Hidden(), id, n, part, true)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO cinema_chunks VALUES($1,$2,$3)", id, n, ciphertext); err != nil {
		return nil, err
	}
	received += int64(len(part))
	_, err = tx.ExecContext(ctx, "UPDATE cinema_objects SET received=$2,changed=now() WHERE id=$1", id, received)
	return map[string]any{"received": received, "sha256": fmt.Sprintf("%x", sha256.Sum256(part))}, err
}

// File extensions, upload headers and original paths are never trusted as a
// content type. Only known media containers are available via the player.
func CinemaType(purpose string, b []byte, size int64) string {
	mime := http.DetectContentType(b)
	switch purpose {
	case "backdrop", "poster":
		if slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, mime) {
			return mime
		}
	case "captions":
		if utf8.Valid(b) && bytes.HasPrefix(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), []byte("WEBVTT")) && !bytes.ContainsRune(b, 0) {
			return "text/vtt"
		}
	case "video", "audio":
		ebml := bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3})
		if ebml && bytes.Contains(b, []byte("webm")) {
			return purpose + "/webm"
		}
		if ebml && bytes.Contains(b, []byte("matroska")) {
			return purpose + "/x-matroska"
		}
		if len(b) > 16 && string(b[4:8]) == "ftyp" && int64(binary.BigEndian.Uint32(b[:4])) <= size && binary.BigEndian.Uint32(b[:4]) >= 12 {
			switch string(b[8:12]) {
			case "qt  ":
				return "video/quicktime"
			case "M4A ", "M4B ":
				if purpose == "audio" {
					return "audio/mp4"
				}
			case "avc1", "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "iso7", "iso8", "mp41", "mp42", "M4V ", "MSNV", "dash", "3gp4", "3gp5", "3gp6":
				return purpose + "/mp4"
			}
		}
		if bytes.HasPrefix(b, []byte("OggS")) {
			return purpose + "/ogg"
		}
		if purpose == "audio" {
			if mime == "audio/mpeg" || len(b) > 3 && b[0] == 0xff && b[1]&0xe0 == 0xe0 {
				return "audio/mpeg"
			}
			if bytes.HasPrefix(b, []byte("fLaC")) {
				return "audio/flac"
			}
			if mime == "audio/wave" || mime == "audio/wav" {
				return "audio/wav"
			}
		}
		if purpose == "video" && len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "AVI " {
			return "video/x-msvideo"
		}
	}
	return ""
}

type CinemaReader struct {
	Ctx                             context.Context `json:"-"`
	Db                              *sql.DB         `json:"-"`
	Session, Token, owner, id, mime string          `json:"-"`
	hidden                          bool
	size, pos                       int64
	Part                            int64 `json:"-"`
	data                            []byte
}

// Authorize across the parent title and any dependent subtitle, audio or image.
// A ticket by itself never grants access. Check the same session, role,
// current share and both time-limited grants on every decrypted chunk.
const cinemaStreamSQL = ` FROM cinema_streams t
 JOIN sessions s ON s.digest=t.session_key AND s.expires>clock_timestamp()
 JOIN members m ON m.id=s.member AND m.active
 LEFT JOIN cinema_access p ON p.member=m.id LEFT JOIN lifeos_access l ON l.member=m.id
 JOIN cinema_objects o ON o.id=t.parent AND o.state='ready' AND o.purpose='video'
 JOIN members author ON author.id=o.owner AND author.active
 JOIN cinema_objects f ON f.id=t.object_id AND f.state='ready' AND f.owner=o.owner AND f.concealed=o.concealed
 WHERE t.token=$1 AND t.session_key=$2 AND t.expires>clock_timestamp()
 AND (m.role='owner' OR (coalesce(p.enabled,true) AND o.age<=coalesce(p.max_age,CASE WHEN l.restricted THEN 12 ELSE 18 END)))
 AND (o.owner=m.id OR (o.share AND NOT o.concealed))
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=m.id AND app='cinema') OR
 EXISTS(SELECT FROM lifeos_app_grant WHERE member=m.id AND app='cinema' AND session_key=s.digest AND expires>clock_timestamp()))
 AND ((NOT o.concealed AND t.proof='') OR
 (o.concealed AND NOT coalesce(l.restricted,false) AND coalesce(p.max_age,18)=18 AND
 EXISTS(SELECT FROM cinema_grant WHERE member=m.id AND session_key=s.digest AND proof=t.proof AND expires>clock_timestamp())))`

func (f *CinemaReader) Seek(n int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		n += f.pos
	case io.SeekEnd:
		n += f.size
	default:
		return 0, errors.New("invalid range")
	}
	if n < 0 || n > f.size {
		return f.pos, errors.New("invalid range")
	}
	f.pos = n
	return n, nil
}

func (f *CinemaReader) Read(buf []byte) (int, error) {
	if f.pos >= f.size {
		return 0, io.EOF
	}
	index := f.pos / CinemaChunk
	if index != f.Part {
		var raw []byte
		err := f.Db.QueryRowContext(f.Ctx, "SELECT (SELECT data FROM cinema_chunks WHERE object_id=f.id AND part=$3)"+cinemaStreamSQL, f.Token, f.Session, index).Scan(&raw)
		if err != nil {
			return 0, io.ErrClosedPipe
		}
		f.data, err = CinemaPart(f.owner, f.hidden, f.id, index, raw, false)
		if err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		f.Part = index
	}
	off := f.pos % CinemaChunk
	if off >= int64(len(f.data)) {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(buf, f.data[off:])
	f.pos += int64(n)
	return n, nil
}

func StreamCinema(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	f := CinemaReader{Ctx: r.Context(), Db: s.Db, Token: platform.Digest(r.PathValue("token")), Session: platform.SessionDigest(r), Part: -1}
	if f.Session == "" {
		return nil, platform.Unauthenticated
	}
	if err := s.Db.QueryRowContext(f.Ctx, "SELECT f.owner,f.id,f.media_type,f.bytes,f.concealed"+cinemaStreamSQL, f.Token, f.Session).Scan(&f.owner, &f.id, &f.mime, &f.size, &f.hidden); err != nil {
		return nil, err
	}
	if strings.Contains(r.Header.Get("Range"), ",") {
		return nil, platform.Bad("Request one byte range at a time")
	}
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Type", f.mime)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Disposition", "inline")
	// A session-bound strong validator protects resumed reads without exposing
	// content fingerprints across members or devices.
	h.Set("ETag", `"`+platform.Digest("range/"+f.Session+"/"+f.id)+`"`)
	// Large files are subject to per-read authorization, not the API's 90s JSON timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	http.ServeContent(w, r, "", time.Time{}, &f)
	return nil, nil
}
