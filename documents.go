package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type document struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Owner    string           `json:"owner"`
	Size     int              `json:"size"`
	Created  time.Time        `json:"created"`
	SHA256   string           `json:"sha256"`
	Revision int              `json:"revision"`
	Review   *json.RawMessage `json:"review,omitempty"`
}

func (s *server) uploadRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.upload(r)
}

func (s *server) upload(r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := who(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if err = s.limit(ctx, "upload:"+me.ID, 30); err != nil {
		return nil, err
	}
	if err = r.ParseMultipartForm(11 << 20); err != nil {
		return nil, bad("Maximum upload size is 10 MiB")
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.MultipartForm.File["file"]) != 1 {
		return nil, bad("Choose one document")
	}
	for _, field := range []string{"scan", "statementOCR", "rotate", "straighten", "crop", "revision", "sha256", "confirmShared", "scanKey", "scanDevice"} {
		if len(r.MultipartForm.Value[field]) > 1 {
			return nil, bad("Supply each upload field once")
		}
	}
	// A queued scan is bound to the original sign-in. Older clients still
	// upload without a key and keep the existing duplicate-file warning.
	key := r.PostForm.Get("scanKey")
	device := r.PostForm.Get("scanDevice")
	if key != "" || device != "" {
		if len(key) < 16 || len(key) > 128 || r.PostForm.Get("scan") != "1" || r.PathValue("id") != "" {
			return nil, bad("Choose a saved receipt")
		}
		if device != deviceID(sessionDigest(r)) {
			return nil, problem{409, "This receipt belongs to a different sign-in"}
		}
	}
	f, info, err := r.FormFile("file")
	if err != nil {
		return nil, bad("Choose a receipt or document")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (10<<20)+1))
	if err != nil || len(data) > 10<<20 || len(data) == 0 {
		return nil, bad("Choose a nonempty file up to 10 MiB")
	}
	kind := http.DetectContentType(data)
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "application/pdf": ".pdf"}[kind]
	if ext == "" {
		return nil, bad("Choose a JPEG, PNG or PDF")
	}
	if kind != "application/pdf" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 12000 || cfg.Height > 12000 || cfg.Width*cfg.Height > 32000000 {
			return nil, bad("Image is damaged or too large")
		}
	}
	// A finance statement preview is never an attachment. Return before the
	// storage and sharing paths, even if OCR yields no usable text.
	if r.URL.Path == "/api/v1/finance/statement-ocr" || r.PostForm.Has("statementOCR") {
		if r.URL.Path != "/api/v1/finance/statement-ocr" || r.PostForm.Get("statementOCR") != "1" || kind != "image/png" ||
			r.PathValue("id") != "" || key != "" || r.PostForm.Get("scan") != "" {
			return nil, bad("Choose a single scanned statement page")
		}
		select {
		case s.scanSlots <- struct{}{}:
			defer func() { <-s.scanSlots }()
		default:
			return nil, problem{429, "Scanner busy. Try again shortly."}
		}
		scanCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(scanCtx, "tesseract", "stdin", "stdout", "-l", "eng+ara", "--psm", "6")
		cmd.Stdin = bytes.NewReader(data)
		text, err := cmd.Output()
		if err != nil || len(text) > 128<<10 {
			return nil, bad("Cannot read this page. Export a CSV or try a clearer scan.")
		}
		return fields{"text": string(text)}, nil
	}
	filename := filepath.Base(strings.ReplaceAll(info.Filename, "\\", "/"))
	base := strings.TrimSpace(strings.TrimSuffix(filename, filepath.Ext(filename)))
	if !cleanName(base) || strings.ContainsRune(base, 0) {
		base = "Receipt"
	}
	d := document{ID: randomID(), Owner: me.ID, Name: base + ext, Size: len(data)}
	var scan *receipt
	if r.PostForm.Get("scan") == "1" && kind != "application/pdf" {
		select {
		case s.scanSlots <- struct{}{}:
		default:
			return nil, problem{429, "Scanner busy. Try again shortly."}
		}
		defer func() { <-s.scanSlots }()
		scanCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		processed, err := scanImage(scanCtx, data, r.PostForm)
		if err != nil {
			return nil, err
		}
		// Retry uncertain totals and inconsistent arithmetic using another
		// layout. Keep a complete candidate together, including its raw text.
		disagree := false
		for pass, mode := range []string{"4", "6", "4"} {
			if scanCtx.Err() != nil {
				break
			}
			languages := "eng+ara"
			if pass > 0 && scan != nil && strings.IndexFunc(scan.Text, func(r rune) bool { return unicode.In(r, unicode.Arabic) }) >= 0 {
				languages = "ara+eng"
			}
			if pass == 2 {
				processed = boostReceipt(scanCtx, processed)
			}
			cmd := exec.CommandContext(scanCtx, "tesseract", "stdin", "stdout", "-l", languages, "--psm", mode)
			cmd.Stdin = bytes.NewReader(processed)
			text, scanErr := cmd.Output()
			if scanErr != nil {
				break
			}
			draft := extract(string(text))
			if scan != nil && draft.Amount != "" && scan.Amount != "" && !sameReceiptTotal(*scan, draft) {
				disagree = true
			}
			if scan == nil || receiptQuality(draft) > receiptQuality(*scan) {
				scan = &draft
			}
			if draft.Confidence == "high" || pass == 1 && draft.Confidence == "medium" && draft.Total != "" {
				break
			}
		}
		if disagree && scan != nil {
			scan.Confidence = "low"
			scan.Mismatch = true
			scan.Warnings = append(scan.Warnings, "Scan attempts disagree on the total. Check the printed receipt.")
		}
	}
	if scan == nil && r.PostForm.Get("scan") == "1" {
		scan = &receipt{}
		scan.reconcile()
		scan.Confidence = "unavailable"
		scan.Warnings = []string{"The scanner could not read this file. Check it manually."}
	}
	// OCR happens outside the transaction. Recheck the active session before
	// saving bytes or disclosing duplicate hints.
	write, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer write.Rollback()
	st, err := loadState(ctx, write, r, true)
	if err != nil {
		return nil, err
	}
	if st.Me.ID != d.Owner {
		return nil, unauthenticated
	}
	// Repeat OCR on demand, but create the document and its receipt once.
	// Look up the key before checking quota so a full account can recover.
	var operation, fingerprint string
	recovered := false
	if key != "" {
		hash := sha256.Sum256(data)
		content := hex.EncodeToString(hash[:])
		operation = digest("receipt-scan\x00" + device + "\x00" + key)
		spec, _ := json.Marshal([]string{content, d.Name, r.PostForm.Get("crop"), r.PostForm.Get("rotate"), r.PostForm.Get("straighten")})
		fingerprint = "scan/" + digest(string(spec))
		var saved, id string
		lookup := write.QueryRowContext(ctx, "SELECT fingerprint,record FROM request_keys WHERE member=$1 AND key=$2", me.ID, operation).Scan(&saved, &id)
		if lookup == nil {
			if saved != fingerprint {
				return nil, problem{409, "The saved scan changed. Check Documents before trying again."}
			}
			lookup = write.QueryRowContext(ctx, "SELECT created,sha256,revision FROM uploads WHERE id=$1 AND owner=$2", id, me.ID).Scan(&d.Created, &d.SHA256, &d.Revision)
			if errors.Is(lookup, sql.ErrNoRows) || (lookup == nil && (d.Revision != 1 || d.SHA256 != content)) {
				return nil, problem{409, "This receipt was already saved and has changed. Check Documents."}
			}
			if lookup != nil {
				return nil, lookup
			}
			recovered = true
			d.ID = id
		} else if !errors.Is(lookup, sql.ErrNoRows) {
			return nil, lookup
		}
	}
	if !recovered {
		used, quota, err := memberStorage(ctx, write, d.Owner)
		if err != nil {
			return nil, err
		}
		if quota > 0 && used+int64(len(data)) > int64(quota)<<20 {
			return nil, problem{413, "This upload exceeds your document storage limit"}
		}
		if id := r.PathValue("id"); id != "" {
			d.ID = id
			err = replaceDocument(ctx, write, r, &d, data, kind)
		} else {
			err = write.QueryRowContext(ctx, `INSERT INTO uploads(id,owner,name,data,mime)
			VALUES ($1,$2,$3,$4,$5) RETURNING created,sha256,revision`, d.ID, d.Owner, d.Name, data, kind).Scan(&d.Created, &d.SHA256, &d.Revision)
		}
		if err != nil {
			return nil, err
		}
		if key != "" {
			if _, err = write.ExecContext(ctx, "INSERT INTO request_keys(member,key,fingerprint,record) VALUES($1,$2,$3,$4)", me.ID, operation, fingerprint, d.ID); err != nil {
				return nil, err
			}
		}
	}
	var duplicate bool
	err = write.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM uploads WHERE owner=$1 AND sha256=$2 AND id<>$3)`, d.Owner, d.SHA256, d.ID).Scan(&duplicate)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"document": d, "duplicate": duplicate}
	if scan != nil {
		if err = duplicateReceipt(ctx, write, d.Owner, d.ID, scan); err != nil {
			return nil, err
		}
		scan.Duplicate = scan.Duplicate || duplicate
		result["receipt"] = scan
	}
	return result, write.Commit()
}

func replaceDocument(ctx context.Context, tx *sql.Tx, r *http.Request, d *document, data []byte, kind string) error {
	current, err := editableDocument(ctx, tx, d.Owner, d.ID)
	if err != nil {
		return err
	}
	if strconv.Itoa(current.Revision) != r.PostForm.Get("revision") || !strings.EqualFold(current.SHA256, r.PostForm.Get("sha256")) {
		return problem{409, "The document changed. Reload before replacing it"}
	}
	var shared bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM entries WHERE body->>'documentId'=$1
		AND body->>'visibility' IN ('household','member'))`, d.ID).Scan(&shared); err != nil {
		return err
	}
	if shared && r.PostForm.Get("confirmShared") != "1" {
		return problem{409, "Confirm that linked members may see the replacement"}
	}
	sum := sha256.Sum256(data)
	if current.SHA256 == hex.EncodeToString(sum[:]) {
		return problem{409, "This file is already the current document"}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO upload_versions(document_id,revision,name,data,mime,sha256,review)
		SELECT id,revision,name,data,mime,sha256,review FROM uploads WHERE id=$1`, d.ID); err != nil {
		return err
	}
	return tx.QueryRowContext(ctx, `UPDATE uploads SET name=$2,data=$3,mime=$4,review=NULL,revision=revision+1
		WHERE id=$1 RETURNING created,sha256,revision`, d.ID, d.Name, data, kind).Scan(&d.Created, &d.SHA256, &d.Revision)
}

func download(w http.ResponseWriter, r *http.Request, tx *sql.Tx, st state) error {
	id := r.PathValue("id")
	linked := false
	for _, rec := range st.Records {
		if rec.DocumentID == id {
			linked = true
			break
		}
	}
	var data []byte
	var kind, name, checksum string
	var rev int
	if r.URL.Query().Has("revision") {
		n, err := strconv.Atoi(r.URL.Query().Get("revision"))
		if err != nil || n <= 0 || n > 2147483647 {
			return bad("Select an existing document revision")
		}
		rev = n
	}
	// Only the owner may retrieve a prior file. A new sharing grant must
	// never expose an earlier, potentially unrelated attachment.
	err := tx.QueryRowContext(r.Context(), `SELECT data,mime,name,sha256 FROM uploads
		WHERE id=$1 AND (owner=$2 OR $3) AND ($4::integer=0 OR revision=$4)
		UNION ALL SELECT v.data,v.mime,v.name,v.sha256 FROM upload_versions v
		JOIN uploads d ON d.id=v.document_id WHERE d.id=$1 AND d.owner=$2 AND v.revision=$4`, id, st.Me.ID, linked, rev).Scan(&data, &kind, &name, &checksum)
	if errors.Is(err, sql.ErrNoRows) {
		return missing
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != checksum {
		return problem{500, "Document checksum mismatch"}
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-SHA256", checksum)
	w.Header().Set("Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(digest[:])+":")
	_, err = w.Write(data)
	return err
}
