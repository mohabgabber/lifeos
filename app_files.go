package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const appChunk = 1 << 20

type appFile struct {
	ID       string `json:"id"`
	Slot     string `json:"slot"`
	Mime     string `json:"mime"`
	Size     int64  `json:"size"`
	Received int64  `json:"received"`
	Checksum string `json:"checksum,omitempty"`
	item     string
}

func (a appRequest) beginFile(item, slot, fingerprint string, size int64) (appFile, error) {
	var f appFile
	// An individual encrypted part has a signed 32-bit database index.
	unlimited := academyStorage(a.App)
	if size < 1 || (size-1)/appChunk > 1<<31-1 || (!unlimited && size > int64(a.Quota)<<20) {
		return f, problem{413, "Choose a smaller file"}
	}
	if len(fingerprint) < 12 || len(fingerprint) > 1024 {
		return f, bad("Supply the original file fingerprint")
	}
	hash, err := appProof(a.App, a.ID, "upload/"+slot, fmt.Sprint(fingerprint, "/", size))
	if err != nil {
		return f, err
	}
	if _, err = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,774))", a.App); err != nil {
		return f, err
	}
	err = a.tx.QueryRowContext(a.ctx, "SELECT id,item,slot,total,received FROM lifeos_file WHERE app=$1 AND owner=$2 AND slot=$3 AND fingerprint=$4 AND checksum=''", a.App, a.ID, slot, hash).Scan(&f.ID, &f.item, &f.Slot, &f.Size, &f.Received)
	if err == nil {
		return f, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return f, err
	}
	if !unlimited {
		var total, used, count int64
		if err = a.tx.QueryRowContext(a.ctx, `SELECT coalesce(sum(total),0),coalesce(sum(total) FILTER(WHERE owner=$2),0),count(*) FILTER(WHERE owner=$2)
 FROM lifeos_file WHERE app=$1`, a.App, a.ID).Scan(&total, &used, &count); err != nil {
			return f, err
		}
		mb, configured := storageLimitMB(a.ctx, a.tx, a.App)
		if !configured {
			return f, problem{503, "Storage is unavailable"}
		}
		if size > (mb<<20)-total || size > (int64(a.Quota)<<20)-used || count >= 50000 {
			return f, problem{413, "Storage allowance reached. Clear unused files and try again."}
		}
	} else {
		// Keep the abuse guard on unfinished uploads without counting a
		// member's existing courses or research against it.
		var pending int64
		if err = a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM lifeos_file WHERE app=$1 AND owner=$2 AND checksum=''", a.App, a.ID).Scan(&pending); err != nil {
			return f, err
		}
		if pending >= 50000 {
			return f, problem{413, "Finish or cancel pending uploads first."}
		}
	}
	f = appFile{ID: randomID(), Slot: slot, Size: size, item: item}
	_, err = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_file(app,owner,item,id,slot,total,fingerprint) VALUES($1,$2,$3,$4,$5,$6,$7)", a.App, a.ID, item, f.ID, slot, size, hash)
	return f, err
}
func (a appRequest) file(id string) (appFile, error) {
	var f appFile
	err := a.tx.QueryRowContext(a.ctx, "SELECT id,item,slot,total,received,checksum,mime FROM lifeos_file WHERE app=$1 AND owner=$2 AND id=$3 FOR UPDATE", a.App, a.ID, id).Scan(&f.ID, &f.item, &f.Slot, &f.Size, &f.Received, &f.Checksum, &f.Mime)
	return f, err
}
func fileAAD(id string, index int64) string { return "file/" + id + "/" + strconv.FormatInt(index, 10) }
func (a appRequest) writeFile(f appFile, b []byte) error {
	if f.Checksum != "" || len(b) == 0 || f.Received%appChunk != 0 || int64(len(b)) != min(appChunk, f.Size-f.Received) {
		return bad("Check upload size and offset")
	}
	n := f.Received / appChunk
	raw, err := appSeal(a.App, a.ID, fileAAD(f.ID, n), b, true)
	if err != nil {
		return err
	}
	if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_file_part(app,file_id,part,sealed) VALUES($1,$2,$3,$4)", a.App, f.ID, n, raw); err != nil {
		return err
	}
	_, err = a.tx.ExecContext(a.ctx, "UPDATE lifeos_file SET received=received+$3 WHERE app=$1 AND id=$2", a.App, f.ID, len(b))
	return err
}
func (a appRequest) chunk(r *http.Request) (any, error) {
	id := r.Header.Get("X-Upload")
	offset, err := strconv.ParseInt(r.Header.Get("X-Offset"), 10, 64)
	if err != nil || offset < 0 {
		return nil, bad("Check the upload offset")
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, appChunk+1))
	if err != nil || len(b) > appChunk {
		return nil, bad("Send up to one MiB per part")
	}
	f, err := a.file(id)
	if err != nil {
		return nil, err
	}
	if f.Received != offset {
		return nil, problem{409, "Resume from the server position"}
	}
	if err = a.writeFile(f, b); err != nil {
		return nil, err
	}
	return fields{"received": offset + int64(len(b)), "sha256": fmt.Sprintf("%x", sha256.Sum256(b))}, nil
}

func (a appRequest) inspectFile(f appFile, limit int) ([]byte, string, error) {
	if f.Size != f.Received || f.Checksum != "" {
		return nil, "", bad("Complete the original upload first")
	}
	return a.readSealedParts(f, limit)
}

// The caller must validate the file's owner and purpose before decrypting.
func (a appRequest) readFilePart(f appFile, part int64) ([]byte, error) {
	var sealed []byte
	if err := a.tx.QueryRowContext(a.ctx, "SELECT sealed FROM lifeos_file_part WHERE app=$1 AND file_id=$2 AND part=$3", a.App, f.ID, part).Scan(&sealed); err != nil {
		return nil, err
	}
	raw, err := appSeal(a.App, a.ID, fileAAD(f.ID, part), sealed, false)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != min(appChunk, f.Size-part*appChunk) {
		return nil, bad("File ended early")
	}
	return raw, nil
}

func (a appRequest) readSealedParts(f appFile, limit int) ([]byte, string, error) {
	sum := sha256.New()
	var header []byte
	for offset := int64(0); offset < f.Size; offset += appChunk {
		raw, err := a.readFilePart(f, offset/appChunk)
		if err != nil {
			return nil, "", err
		}
		if len(header) < limit {
			header = append(header, raw[:min(limit-len(header), len(raw))]...)
		}
		sum.Write(raw)
	}
	return header, hex.EncodeToString(sum.Sum(nil)), nil
}
func (a appRequest) publishFile(f appFile, mime, checksum string) error {
	if mime == "" || checksum == "" {
		return bad("Unrecognized media")
	}
	if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file WHERE app=$1 AND item=$2 AND slot=$3 AND owner=$4 AND checksum<>'' AND id<>$5", a.App, f.item, f.Slot, a.ID, f.ID); err != nil {
		return err
	}
	_, err := a.tx.ExecContext(a.ctx, "UPDATE lifeos_file SET mime=$3,checksum=$4 WHERE app=$1 AND id=$2 AND owner=$5 AND received=total", a.App, f.ID, mime, checksum, a.ID)
	return err
}

func (a appRequest) ticket(id, slot string, offline bool) (fields, error) {
	x, err := a.get(id, false)
	if err != nil {
		return nil, err
	}
	var f appFile
	err = a.tx.QueryRowContext(a.ctx, "SELECT id,total,mime FROM lifeos_file WHERE app=$1 AND item=$2 AND slot=$3 AND checksum<>''", a.App, x.ID, slot).Scan(&f.ID, &f.Size, &f.Mime)
	if err != nil {
		return nil, err
	}
	token := randomID()
	until := time.Now().UTC().Add(4 * time.Hour)
	if offline {
		until = time.Now().UTC().Add(30 * time.Minute)
	}
	if a.Until.Before(until) {
		until = a.Until
	}
	if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file_ticket WHERE expires<now()"); err != nil {
		return nil, err
	}
	if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_file_ticket VALUES($1,$2,$3,$4,$5)", a.App, a.Session, f.ID, digest(token), until); err != nil {
		return nil, err
	}
	result := fields{"path": "/api/v1/" + a.App + "/file/" + token, "size": f.Size, "mime": f.Mime, "file": f.ID, "expiresAt": until}
	if offline {
		key, e := appProof(a.App, a.ID, "offline/"+a.Session, f.ID)
		if e != nil {
			return nil, e
		}
		result["key"] = key
	}
	return result, nil
}

type appStream struct {
	ctx                            context.Context
	db                             *sql.DB
	app, token, session, owner, id string
	pos, size, index               int64
	data                           []byte
}

const appFileACL = ` FROM lifeos_file_ticket t
 JOIN sessions s ON s.digest=t.session_key AND s.expires>clock_timestamp()
 JOIN members m ON m.id=s.member AND m.active
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.app=t.app AND p.member=s.member
 JOIN lifeos_file f ON f.app=t.app AND f.id=t.file_id AND f.checksum<>''
 JOIN lifeos_item i ON i.app=t.app AND i.id=f.item AND i.owner=f.owner
 JOIN members author ON author.id=i.owner AND author.active
 WHERE t.app=$1 AND t.token=$2 AND t.session_key=$3 AND t.expires>clock_timestamp()
 AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))
 AND (i.owner=m.id OR i.audience<>'private')
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE app=t.app AND member=m.id)
 OR EXISTS(SELECT FROM lifeos_app_grant WHERE app=t.app AND member=m.id AND session_key=s.digest AND expires>clock_timestamp()))`

func (f *appStream) Seek(n int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		n += f.pos
	case io.SeekEnd:
		n += f.size
	default:
		return 0, errors.New("invalid position")
	}
	if n < 0 || n > f.size {
		return f.pos, errors.New("invalid position")
	}
	f.pos = n
	return n, nil
}
func (f *appStream) Read(p []byte) (int, error) {
	if f.pos >= f.size {
		return 0, io.EOF
	}
	index := f.pos / appChunk
	if index != f.index {
		var sealed []byte
		err := f.db.QueryRowContext(f.ctx, "SELECT (SELECT sealed FROM lifeos_file_part WHERE app=f.app AND file_id=f.id AND part=$4)"+appFileACL, f.app, f.token, f.session, index).Scan(&sealed)
		if err != nil {
			return 0, io.ErrClosedPipe
		}
		f.data, err = appSeal(f.app, f.owner, fileAAD(f.id, index), sealed, false)
		if err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		f.index = index
	}
	off := f.pos % appChunk
	if off >= int64(len(f.data)) {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, f.data[off:])
	f.pos += int64(n)
	return n, nil
}
func (s *server) serveAppFile(w http.ResponseWriter, r *http.Request, app string) error {
	f := appStream{ctx: r.Context(), db: s.db, app: app, token: digest(r.PathValue("token")), session: sessionDigest(r), index: -1}
	if f.session == "" {
		return unauthenticated
	}
	var mime string
	if err := s.db.QueryRowContext(f.ctx, "SELECT f.owner,f.id,f.total,f.mime"+appFileACL, app, f.token, f.session).Scan(&f.owner, &f.id, &f.size, &mime); err != nil {
		if app == "music" && errors.Is(err, sql.ErrNoRows) {
			return s.servePodcast(w, r, f.token, f.session)
		}
		return err
	}
	if strings.Contains(r.Header.Get("Range"), ",") {
		return bad("Request one byte range at a time")
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Content-Disposition", "inline")
	// A session-bound strong validator protects resumed reads without exposing
	// content fingerprints across members or devices.
	h.Set("ETag", `"`+digest("range/"+f.session+"/"+f.id)+`"`)
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	http.ServeContent(w, r, "", time.Time{}, &f)
	return nil
}

func storeAppAsset(a appRequest, id, slot, mime string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	f, err := a.beginFile(id, slot, id+"/"+slot, int64(len(data)))
	if err != nil {
		return err
	}
	for f.Received < f.Size {
		next := min(f.Size, f.Received+appChunk)
		if err = a.writeFile(f, data[f.Received:next]); err != nil {
			return err
		}
		f.Received = next
	}
	return a.publishFile(f, mime, fmt.Sprintf("%x", sha256.Sum256(data)))
}
