package finance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"io"
	financemodel "lifeos/backend/finance/model"
	financeservice "lifeos/backend/finance/service"
	householdpkg "lifeos/backend/household"
	"lifeos/backend/internal/platform"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

func UploadRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	return upload(s, r)
}

func upload(s *platform.Server, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := platform.Who(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if err = s.Limit(ctx, "upload:"+me.ID, 30); err != nil {
		return nil, err
	}
	if err = r.ParseMultipartForm(11 << 20); err != nil {
		return nil, platform.Bad("Maximum upload size is 10 MiB")
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.MultipartForm.File["file"]) != 1 {
		return nil, platform.Bad("Choose one document")
	}
	for _, field := range []string{"scan", "statementOCR", "rotate", "straighten", "crop", "revision", "sha256", "confirmShared", "scanKey", "scanDevice"} {
		if len(r.MultipartForm.Value[field]) > 1 {
			return nil, platform.Bad("Supply each upload field once")
		}
	}
	// A queued scan is bound to the original sign-in. Older clients still
	// upload without a key and keep the existing duplicate-file warning.
	key := r.PostForm.Get("scanKey")
	device := r.PostForm.Get("scanDevice")
	if key != "" || device != "" {
		if len(key) < 16 || len(key) > 128 || r.PostForm.Get("scan") != "1" || r.PathValue("id") != "" {
			return nil, platform.Bad("Choose a saved receipt")
		}
		if device != platform.DeviceID(platform.SessionDigest(r)) {
			return nil, platform.Problem{Code: 409, Text: "This receipt belongs to a different sign-in"}
		}
	}
	f, info, err := r.FormFile("file")
	if err != nil {
		return nil, platform.Bad("Choose a receipt or document")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (10<<20)+1))
	if err != nil || len(data) > 10<<20 || len(data) == 0 {
		return nil, platform.Bad("Choose a nonempty file up to 10 MiB")
	}
	kind := http.DetectContentType(data)
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "application/pdf": ".pdf"}[kind]
	if ext == "" {
		return nil, platform.Bad("Choose a JPEG, PNG or PDF")
	}
	if kind != "application/pdf" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 12000 || cfg.Height > 12000 || cfg.Width*cfg.Height > 32000000 {
			return nil, platform.Bad("Image is damaged or too large")
		}
	}
	// A finance statement preview is never an attachment. Return before the
	// storage and sharing paths, even if OCR yields no usable text.
	if r.URL.Path == "/api/v1/finance/statement-ocr" || r.PostForm.Has("statementOCR") {
		if r.URL.Path != "/api/v1/finance/statement-ocr" || r.PostForm.Get("statementOCR") != "1" || kind != "image/png" ||
			r.PathValue("id") != "" || key != "" || r.PostForm.Get("scan") != "" {
			return nil, platform.Bad("Choose a single scanned statement page")
		}
		select {
		case s.ScanSlots <- struct{}{}:
			defer func() { <-s.ScanSlots }()
		default:
			return nil, platform.Problem{Code: 429, Text: "Scanner busy. Try again shortly."}
		}
		scanCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(scanCtx, "tesseract", "stdin", "stdout", "-l", "eng+ara", "--psm", "6")
		cmd.Stdin = bytes.NewReader(data)
		text, err := cmd.Output()
		if err != nil || len(text) > 128<<10 {
			return nil, platform.Bad("Cannot read this page. Export a CSV or try a clearer scan.")
		}
		return platform.Fields{"text": string(text)}, nil
	}
	filename := filepath.Base(strings.ReplaceAll(info.Filename, "\\", "/"))
	base := strings.TrimSpace(strings.TrimSuffix(filename, filepath.Ext(filename)))
	if !platform.CleanName(base) || strings.ContainsRune(base, 0) {
		base = "Receipt"
	}
	d := financemodel.Document{ID: platform.RandomID(), Owner: me.ID, Name: base + ext, Size: len(data)}
	var scan *financemodel.Receipt
	if r.PostForm.Get("scan") == "1" && kind != "application/pdf" {
		select {
		case s.ScanSlots <- struct{}{}:
		default:
			return nil, platform.Problem{Code: 429, Text: "Scanner busy. Try again shortly."}
		}
		defer func() { <-s.ScanSlots }()
		scanCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		processed, err := financemodel.ScanImage(scanCtx, data, r.PostForm)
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
				processed = financemodel.BoostReceipt(scanCtx, processed)
			}
			cmd := exec.CommandContext(scanCtx, "tesseract", "stdin", "stdout", "-l", languages, "--psm", mode)
			cmd.Stdin = bytes.NewReader(processed)
			text, scanErr := cmd.Output()
			if scanErr != nil {
				break
			}
			draft := financemodel.Extract(string(text))
			if scan != nil && draft.Amount != "" && scan.Amount != "" && !financemodel.SameReceiptTotal(*scan, draft) {
				disagree = true
			}
			if scan == nil || financemodel.ReceiptQuality(draft) > financemodel.ReceiptQuality(*scan) {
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
		scan = &financemodel.Receipt{}
		scan.Reconcile()
		scan.Confidence = "unavailable"
		scan.Warnings = []string{"The scanner could not read this file. Check it manually."}
	}
	// OCR happens outside the transaction. Recheck the active session before
	// saving bytes or disclosing duplicate hints.
	write, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer write.Rollback()
	st, err := financeservice.LoadState(ctx, write, r, true)
	if err != nil {
		return nil, err
	}
	if st.Me.ID != d.Owner {
		return nil, platform.Unauthenticated
	}
	// Repeat OCR on demand, but create the document and its receipt once.
	// Look up the key before checking quota so a full account can recover.
	var operation, fingerprint string
	recovered := false
	if key != "" {
		hash := sha256.Sum256(data)
		content := hex.EncodeToString(hash[:])
		operation = platform.Digest("receipt-scan\x00" + device + "\x00" + key)
		spec, _ := json.Marshal([]string{content, d.Name, r.PostForm.Get("crop"), r.PostForm.Get("rotate"), r.PostForm.Get("straighten")})
		fingerprint = "scan/" + platform.Digest(string(spec))
		var saved, id string
		lookup := write.QueryRowContext(ctx, "SELECT fingerprint,record FROM request_keys WHERE member=$1 AND key=$2", me.ID, operation).Scan(&saved, &id)
		if lookup == nil {
			if saved != fingerprint {
				return nil, platform.Problem{Code: 409, Text: "The saved scan changed. Check Documents before trying again."}
			}
			lookup = write.QueryRowContext(ctx, "SELECT created,sha256,revision FROM uploads WHERE id=$1 AND owner=$2", id, me.ID).Scan(&d.Created, &d.SHA256, &d.Revision)
			if errors.Is(lookup, sql.ErrNoRows) || (lookup == nil && (d.Revision != 1 || d.SHA256 != content)) {
				return nil, platform.Problem{Code: 409, Text: "This receipt was already saved and has changed. Check Documents."}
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
		used, quota, err := householdpkg.MemberStorage(ctx, write, d.Owner)
		if err != nil {
			return nil, err
		}
		if quota > 0 && used+int64(len(data)) > int64(quota)<<20 {
			return nil, platform.Problem{Code: 413, Text: "This upload exceeds your document storage limit"}
		}
		if id := r.PathValue("id"); id != "" {
			d.ID = id
			err = financemodel.ReplaceDocument(ctx, write, r, &d, data, kind)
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
		if err = financemodel.DuplicateReceipt(ctx, write, d.Owner, d.ID, scan); err != nil {
			return nil, err
		}
		scan.Duplicate = scan.Duplicate || duplicate
		result["receipt"] = scan
	}
	return result, write.Commit()
}
