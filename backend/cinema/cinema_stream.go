package cinema

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

func CinemaFinish(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (any, error) {
	x, err := cinemamodel.CinemaOne(ctx, tx, a, in.ID, true)
	if err != nil {
		return nil, err
	}
	if !x.Owned {
		return nil, platform.Missing
	}
	if x.State == "ready" {
		return map[string]any{"id": x.ID, "checksum": x.Checksum}, nil
	}
	if x.State != "pending" || x.Received != x.Size {
		return nil, platform.Bad("Complete the upload first")
	}
	hash := sha256.New()
	var header []byte
	var total int64
	for i := int64(0); total < x.Size; i++ {
		var sealed []byte
		if err = tx.QueryRowContext(ctx, "SELECT data FROM cinema_chunks WHERE object_id=$1 AND part=$2", x.ID, i).Scan(&sealed); err != nil {
			return nil, err
		}
		chunk, e := cinemamodel.CinemaPart(a.ID, a.Hidden(), x.ID, i, sealed, false)
		if e != nil {
			return nil, e
		}
		if int64(len(chunk)) != min(int64(cinemamodel.CinemaChunk), x.Size-total) {
			return nil, platform.Bad("Incomplete media part")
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
		return nil, platform.Bad("Checksum mismatch. Select the original file again.")
	}
	mime := cinemamodel.CinemaType(x.Purpose, header, x.Size)
	if mime == "" {
		return nil, platform.Problem{Code: 415, Text: "Unsupported media. Choose MP4, WebM, MKV, a supported audio track, WebVTT or raster artwork."}
	}
	if !in.Confirm {
		var prior string
		e := tx.QueryRowContext(ctx, `SELECT id FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND purpose=$3 AND checksum=$4 AND state='ready' ORDER BY created LIMIT 1`, a.ID, a.Hidden(), x.Purpose, checksum).Scan(&prior)
		if e == nil {
			return map[string]any{"duplicate": prior, "checksum": checksum, "id": x.ID}, nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
	}
	if !a.Expires.IsZero() && !a.Expires.After(time.Now()) {
		return nil, cinemamodel.CinemaLocked
	}
	_, err = tx.ExecContext(ctx, `UPDATE cinema_objects SET media_type=$2,state='ready',checksum=$3,changed=now(),version=version+1 WHERE id=$1`, x.ID, mime, checksum)
	return map[string]any{"id": x.ID, "checksum": checksum, "mime": mime}, err
}

func cinemaTicket(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (any, error) {
	x, err := cinemamodel.CinemaOne(ctx, tx, a, in.ID, false)
	if err != nil {
		return nil, err
	}
	if x.State != "ready" || x.Purpose != "video" {
		return nil, platform.Missing
	}
	id := x.ID
	mime := x.Mime
	size := x.Size
	ttl := 4 * time.Hour
	if in.Asset != "" && in.Asset != x.ID {
		kind := ""
		for purpose, ids := range x.Metadata.Attachments() {
			if slices.Contains(ids, in.Asset) {
				kind = purpose
			}
		}
		if kind == "" {
			return nil, platform.Missing
		}
		id = in.Asset
		if err = tx.QueryRowContext(ctx, "SELECT media_type,bytes FROM cinema_objects WHERE id=$1 AND owner=$2 AND concealed=$3 AND purpose=$4 AND state='ready'", id, x.Owner, a.Hidden(), kind).Scan(&mime, &size); err != nil {
			return nil, err
		}
		if kind == "poster" || kind == "backdrop" {
			ttl = 5 * time.Minute
		}
	}
	token := platform.RandomID()
	until := time.Now().UTC().Add(ttl)
	if !a.Expires.IsZero() && a.Expires.Before(until) {
		until = a.Expires
	}
	if in.Path != "" {
		// Keep the live URL stable across range requests, PiP and HLS segments.
		token, ok := strings.CutPrefix(in.Path, cinemamodel.CinemaRoot+"play/")
		if !ok || len(token) != 43 {
			return nil, platform.Missing
		}
		updated, e := tx.ExecContext(ctx, `UPDATE cinema_streams SET expires=$1 WHERE token=$2 AND session_key=$3
 AND object_id=$4 AND parent=$5 AND proof=$6 AND expires>clock_timestamp()`, until, platform.Digest(token), a.Session, id, x.ID, a.Proof)
		if e != nil {
			return nil, e
		}
		if n, _ := updated.RowsAffected(); n != 1 {
			return nil, platform.Missing
		}
		return platform.Fields{"path": in.Path, "mime": mime, "size": size, "expiresAt": until}, nil
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE expires<=clock_timestamp()"); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cinema_streams(token,session_key,object_id,parent,proof,expires) VALUES($1,$2,$3,$4,$5,$6)`, platform.Digest(token), a.Session, id, x.ID, a.Proof, until)
	return map[string]any{"path": cinemamodel.CinemaRoot + "play/" + token, "mime": mime, "size": size, "expiresAt": until}, err
}
