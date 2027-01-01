package model

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Document struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Owner    string           `json:"owner"`
	Size     int              `json:"size"`
	Created  time.Time        `json:"created"`
	SHA256   string           `json:"sha256"`
	Revision int              `json:"revision"`
	Review   *json.RawMessage `json:"review,omitempty"`
}

func ReplaceDocument(ctx context.Context, tx *sql.Tx, r *http.Request, d *Document, data []byte, kind string) error {
	current, err := EditableDocument(ctx, tx, d.Owner, d.ID)
	if err != nil {
		return err
	}
	if strconv.Itoa(current.Revision) != r.PostForm.Get("revision") || !strings.EqualFold(current.SHA256, r.PostForm.Get("sha256")) {
		return platform.Problem{Code: 409, Text: "The document changed. Reload before replacing it"}
	}
	var shared bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM entries WHERE body->>'documentId'=$1
		AND body->>'visibility' IN ('household','member'))`, d.ID).Scan(&shared); err != nil {
		return err
	}
	if shared && r.PostForm.Get("confirmShared") != "1" {
		return platform.Problem{Code: 409, Text: "Confirm that linked members may see the replacement"}
	}
	sum := sha256.Sum256(data)
	if current.SHA256 == hex.EncodeToString(sum[:]) {
		return platform.Problem{Code: 409, Text: "This file is already the current document"}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO upload_versions(document_id,revision,name,data,mime,sha256,review)
		SELECT id,revision,name,data,mime,sha256,review FROM uploads WHERE id=$1`, d.ID); err != nil {
		return err
	}
	return tx.QueryRowContext(ctx, `UPDATE uploads SET name=$2,data=$3,mime=$4,review=NULL,revision=revision+1
		WHERE id=$1 RETURNING created,sha256,revision`, d.ID, d.Name, data, kind).Scan(&d.Created, &d.SHA256, &d.Revision)
}
