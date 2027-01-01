package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"lifeos/backend/internal/platform"
	"mime"
	"net/http"
	"strconv"
)

func Download(w http.ResponseWriter, r *http.Request, tx *sql.Tx, st State) error {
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
			return platform.Bad("Select an existing document revision")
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
		return platform.Missing
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != checksum {
		return platform.Problem{Code: 500, Text: "Document checksum mismatch"}
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-SHA256", checksum)
	w.Header().Set("Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(digest[:])+":")
	_, err = w.Write(data)
	return err
}
