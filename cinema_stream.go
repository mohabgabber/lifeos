package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func cinemaPart(owner string, hidden bool, id string, n int64, src []byte, encrypt bool) ([]byte, error) {
	return cinemaCrypt(owner, hidden, "part/"+id+"/"+strconv.FormatInt(n, 10), src, encrypt)
}
func cinemaWrite(ctx context.Context, tx *sql.Tx, a cinemaActor, id string, offset int64, part []byte) (any, error) {
	var size, received int64
	err := tx.QueryRowContext(ctx, `SELECT bytes,received FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND id=$3 AND state='pending' FOR UPDATE`, a.ID, a.hidden(), id).Scan(&size, &received)
	if err != nil {
		return nil, err
	}
	if offset != received {
		return nil, problem{409, "Resume the upload from the server position"}
	}
	if int64(len(part)) != min(size-offset, int64(cinemaChunk)) {
		return nil, bad("Check the part length")
	}
	n := offset / cinemaChunk
	ciphertext, err := cinemaPart(a.ID, a.hidden(), id, n, part, true)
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
func cinemaType(purpose string, b []byte, size int64) string {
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

func cinemaFinish(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (any, error) {
	x, err := cinemaOne(ctx, tx, a, in.ID, true)
	if err != nil {
		return nil, err
	}
	if !x.Owned {
		return nil, missing
	}
	if x.State == "ready" {
		return map[string]any{"id": x.ID, "checksum": x.Checksum}, nil
	}
	if x.State != "pending" || x.Received != x.Size {
		return nil, bad("Complete the upload first")
	}
	hash := sha256.New()
	var header []byte
	var total int64
	for i := int64(0); total < x.Size; i++ {
		var sealed []byte
		if err = tx.QueryRowContext(ctx, "SELECT data FROM cinema_chunks WHERE object_id=$1 AND part=$2", x.ID, i).Scan(&sealed); err != nil {
			return nil, err
		}
		chunk, e := cinemaPart(a.ID, a.hidden(), x.ID, i, sealed, false)
		if e != nil {
			return nil, e
		}
		if int64(len(chunk)) != min(int64(cinemaChunk), x.Size-total) {
			return nil, bad("Incomplete media part")
		}
		if x.Purpose == "captions" {
			header = append(header, chunk...)
		} else if i == 0 {
			header = chunk[:min(4096, len(chunk))]
		}
		total += int64(len(chunk))
		hash.Write(chunk)
	}
	checksum := hex.EncodeToString(hash.Sum(nil))
	if in.Checksum != "" && !strings.EqualFold(in.Checksum, checksum) {
		return nil, bad("Checksum mismatch. Select the original file again.")
	}
	mime := cinemaType(x.Purpose, header, x.Size)
	if mime == "" {
		return nil, problem{415, "Unsupported media. Choose MP4, WebM, MKV, a supported audio track, WebVTT or raster artwork."}
	}
	if !in.Confirm {
		var prior string
		e := tx.QueryRowContext(ctx, `SELECT id FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND purpose=$3 AND checksum=$4 AND state='ready' ORDER BY created LIMIT 1`, a.ID, a.hidden(), x.Purpose, checksum).Scan(&prior)
		if e == nil {
			return map[string]any{"duplicate": prior, "checksum": checksum, "id": x.ID}, nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
	}
	if !a.expires.IsZero() && !a.expires.After(time.Now()) {
		return nil, cinemaLocked
	}
	_, err = tx.ExecContext(ctx, `UPDATE cinema_objects SET media_type=$2,state='ready',checksum=$3,changed=now(),version=version+1 WHERE id=$1`, x.ID, mime, checksum)
	return map[string]any{"id": x.ID, "checksum": checksum, "mime": mime}, err
}

func cinemaTicket(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (any, error) {
	x, err := cinemaOne(ctx, tx, a, in.ID, false)
	if err != nil {
		return nil, err
	}
	if x.State != "ready" || x.Purpose != "video" {
		return nil, missing
	}
	id := x.ID
	mime := x.Mime
	size := x.Size
	ttl := 4 * time.Hour
	if in.Asset != "" && in.Asset != x.ID {
		kind := ""
		for purpose, ids := range x.Metadata.attachments() {
			if slices.Contains(ids, in.Asset) {
				kind = purpose
			}
		}
		if kind == "" {
			return nil, missing
		}
		id = in.Asset
		if err = tx.QueryRowContext(ctx, "SELECT media_type,bytes FROM cinema_objects WHERE id=$1 AND owner=$2 AND concealed=$3 AND purpose=$4 AND state='ready'", id, x.owner, a.hidden(), kind).Scan(&mime, &size); err != nil {
			return nil, err
		}
		if kind == "poster" || kind == "backdrop" {
			ttl = 5 * time.Minute
		}
	}
	token := randomID()
	until := time.Now().UTC().Add(ttl)
	if !a.expires.IsZero() && a.expires.Before(until) {
		until = a.expires
	}
	if in.Path != "" {
		// Keep the live URL stable across range requests, PiP and HLS segments.
		token, ok := strings.CutPrefix(in.Path, cinemaRoot+"play/")
		if !ok || len(token) != 43 {
			return nil, missing
		}
		updated, e := tx.ExecContext(ctx, `UPDATE cinema_streams SET expires=$1 WHERE token=$2 AND session_key=$3
 AND object_id=$4 AND parent=$5 AND proof=$6 AND expires>clock_timestamp()`, until, digest(token), a.session, id, x.ID, a.proof)
		if e != nil {
			return nil, e
		}
		if n, _ := updated.RowsAffected(); n != 1 {
			return nil, missing
		}
		return fields{"path": in.Path, "mime": mime, "size": size, "expiresAt": until}, nil
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE expires<=clock_timestamp()"); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cinema_streams(token,session_key,object_id,parent,proof,expires) VALUES($1,$2,$3,$4,$5,$6)`, digest(token), a.session, id, x.ID, a.proof, until)
	return map[string]any{"path": cinemaRoot + "play/" + token, "mime": mime, "size": size, "expiresAt": until}, err
}

type cinemaReader struct {
	ctx                             context.Context
	db                              *sql.DB
	session, token, owner, id, mime string
	hidden                          bool
	size, pos                       int64
	part                            int64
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

func (f *cinemaReader) Seek(n int64, whence int) (int64, error) {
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
func (f *cinemaReader) Read(buf []byte) (int, error) {
	if f.pos >= f.size {
		return 0, io.EOF
	}
	index := f.pos / cinemaChunk
	if index != f.part {
		var raw []byte
		err := f.db.QueryRowContext(f.ctx, "SELECT (SELECT data FROM cinema_chunks WHERE object_id=f.id AND part=$3)"+cinemaStreamSQL, f.token, f.session, index).Scan(&raw)
		if err != nil {
			return 0, io.ErrClosedPipe
		}
		f.data, err = cinemaPart(f.owner, f.hidden, f.id, index, raw, false)
		if err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		f.part = index
	}
	off := f.pos % cinemaChunk
	if off >= int64(len(f.data)) {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(buf, f.data[off:])
	f.pos += int64(n)
	return n, nil
}
func (s *server) streamCinema(w http.ResponseWriter, r *http.Request) (any, error) {
	f := cinemaReader{ctx: r.Context(), db: s.db, token: digest(r.PathValue("token")), session: sessionDigest(r), part: -1}
	if f.session == "" {
		return nil, unauthenticated
	}
	if err := s.db.QueryRowContext(f.ctx, "SELECT f.owner,f.id,f.media_type,f.bytes,f.concealed"+cinemaStreamSQL, f.token, f.session).Scan(&f.owner, &f.id, &f.mime, &f.size, &f.hidden); err != nil {
		return nil, err
	}
	if strings.Contains(r.Header.Get("Range"), ",") {
		return nil, bad("Request one byte range at a time")
	}
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Type", f.mime)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Disposition", "inline")
	// A session-bound strong validator protects resumed reads without exposing
	// content fingerprints across members or devices.
	h.Set("ETag", `"`+digest("range/"+f.session+"/"+f.id)+`"`)
	// Large files are subject to per-read authorization, not the API's 90s JSON timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	http.ServeContent(w, r, "", time.Time{}, &f)
	return nil, nil
}
