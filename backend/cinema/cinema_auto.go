package cinema

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

func ImportCinemaTransfers(s *platform.Server, ctx context.Context) {
	m := platform.Member{ID: os.Getenv("LIFEOS_TRANSMISSION_MEMBER"), Role: os.Getenv("LIFEOS_TRANSMISSION_ROLE")}
	c := TransferFor(cinemamodel.CinemaActor{Member: m, Age: 18})
	if c == nil {
		return
	}
	vault := scopedTransfers(cinemamodel.CinemaActor{Member: m, Age: 18, Proof: "vault"})
	// Active copies hold a row lock. Reclaim reservations left behind by crashes.
	_, _ = s.Db.ExecContext(ctx, "DELETE FROM cinema_objects WHERE id IN (SELECT id FROM cinema_objects WHERE state='checking' AND owner=$1 FOR UPDATE SKIP LOCKED)", m.ID)
	for ctx.Err() == nil {
		delay := 6 * time.Second
		if vault != nil {
			_ = ScanCinemaTransfers(s, ctx, vault, m)
		}
		if ScanCinemaTransfers(s, ctx, c, m) != nil {
			delay = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

// This runs independently of the seeding cutoff. Fetch the full manifest
// only for a stopped, verified job that still has work to do.
func ScanCinemaTransfers(s *platform.Server, ctx context.Context, c *TransferClient, m platform.Member) error {
	jobs, e := c.jobs(ctx, "", true)
	if e != nil {
		return e
	}
	ids := []string{}
	now := time.Now()
	if c.verifying == nil {
		c.verifying = make(map[string]time.Time)
	}
	for id, deadline := range c.verifying {
		if now.After(deadline) {
			delete(c.verifying, id)
		}
	}
	for _, job := range jobs {
		if job.Ready {
			ids = append(ids, job.Collection)
			continue
		}
		if job.Error == 0 && job.Status == 0 && job.Metadata == 1 && job.Remaining == 0 && job.Percent == 1 && (job.Unchecked > 0 || job.Verified == 0) && now.After(c.verifying[job.Collection]) {
			if c.rpc(ctx, "torrent-verify", cinemamodel.TransferArgs{"ids": []string{job.ID}}, nil) == nil {
				c.verifying[job.Collection] = now.Add(2 * time.Minute)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, e := s.Db.QueryContext(ctx, `SELECT id FROM cinema_collections WHERE owner=$1 AND id=ANY($2) AND
 (phase='done' OR (phase IN ('retry','storage') AND changed>now()-interval '2 minutes'))`, m.ID, ids)
	if e != nil {
		return e
	}
	skip := map[string]bool{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		skip[id] = true
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, brief := range jobs {
		if !brief.Ready || skip[brief.Collection] {
			continue
		}
		full, e := c.jobs(ctx, brief.ID, false)
		if e != nil {
			return e
		}
		if len(full) != 1 || !full[0].Ready || full[0].Collection != brief.Collection {
			continue
		}
		if e = addTransfer(s, ctx, c, m, full[0]); e != nil {
			phase := "retry"
			var p platform.Problem
			if errors.As(e, &p) && p.Code == 413 {
				phase = "storage"
			}
			_, _ = s.Db.ExecContext(ctx, "UPDATE cinema_collections SET phase=$3,changed=now() WHERE id=$1 AND owner=$2 AND phase<>'done'", brief.Collection, m.ID, phase)
		}
	}
	return CleanVerifiedTransfers(s, ctx, c, m, jobs)
}

func transferActor(ctx context.Context, tx *sql.Tx, m platform.Member) (cinemamodel.CinemaActor, error) {
	a, e := mediamodel.BackgroundMediaAccess(ctx, tx, m.ID, "cinema")
	if e != nil {
		return cinemamodel.CinemaActor{}, e
	}
	if a.Role != m.Role {
		return cinemamodel.CinemaActor{}, platform.Forbidden
	}
	return mediamodel.YoutubeActor(a), nil
}

func addTransfer(s *platform.Server, ctx context.Context, c *TransferClient, m platform.Member, j cinemamodel.TransferJob) error {
	if !c.owns(j) || !j.Ready || j.Collection != cinemamodel.CollectionKey(j) {
		return platform.Forbidden
	}
	// Refuse overlapping jobs across API restarts and rolling deployments.
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = transferActor(ctx, tx, m); e != nil {
		return e
	}
	sealed, e := cinemamodel.CinemaCrypt(m.ID, c.Concealed, "collection/"+j.Collection, []byte(cinemamodel.BoundedTitle(j.Name, 1000)), true)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_collections(id,owner,name) VALUES($1,$2,$3)
 ON CONFLICT(id) DO UPDATE SET phase='adding' WHERE cinema_collections.owner=$2 AND cinema_collections.phase<>'done'`, j.Collection, m.ID, sealed)
	if e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	files := cinemamodel.VideoFiles(j)
	skipped := 0
	var retry error
	for position, file := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e = transferVideo(s, ctx, c, m, j, file, position+1)
		if errors.Is(e, cinemamodel.ErrUnsupportedTransfer) {
			skipped++
			continue
		}
		if errors.Is(e, fs.ErrNotExist) || errors.Is(e, platform.Missing) {
			retry = e
			continue
		}
		if e != nil {
			return e
		}
	}
	if retry != nil {
		return retry
	}
	if c.Concealed {
		_, e = s.Db.ExecContext(ctx, "UPDATE cinema_collections SET phase='done',skipped=$3,changed=clock_timestamp() WHERE id=$1 AND owner=$2", j.Collection, m.ID, skipped)
		return e
	}
	_, e = s.Db.ExecContext(ctx, `WITH imported AS (
 UPDATE cinema_collections SET phase='done',skipped=$3,changed=clock_timestamp() WHERE id=$1 AND owner=$2 RETURNING owner,id
 ) INSERT INTO lifeos_notice(member,app,event,subject)
 SELECT owner,'cinema','complete',id FROM imported WHERE EXISTS(SELECT FROM cinema_collection_items WHERE collection=imported.id)
 ON CONFLICT DO NOTHING`, j.Collection, m.ID, skipped)
	return e
}

func openTransferVideo(c *TransferClient, j cinemamodel.TransferJob, v cinemamodel.TransferFile) (*os.File, fs.FileInfo, error) {
	root, e := os.OpenRoot(c.Stage)
	if e != nil {
		return nil, nil, e
	}
	defer root.Close()
	name := path.Base(j.Dir) + "/" + v.Name
	if !fs.ValidPath(name) || strings.ContainsAny(name, ":\\") {
		return nil, nil, platform.Forbidden
	}
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		info, e := root.Lstat(dir)
		if e != nil {
			return nil, nil, e
		}
		if !info.IsDir() {
			return nil, nil, cinemamodel.ErrUnsupportedTransfer
		}
	}
	info, e := root.Lstat(name)
	if e != nil {
		return nil, nil, e
	}
	if !info.Mode().IsRegular() {
		return nil, nil, cinemamodel.ErrUnsupportedTransfer
	}
	if info.Size() != v.Length {
		return nil, nil, platform.Missing
	}
	f, e := root.Open(name)
	if e != nil {
		return nil, nil, e
	}
	actual, e := f.Stat()
	if e != nil || !os.SameFile(info, actual) || actual.Size() != v.Length {
		f.Close()
		return nil, nil, platform.Missing
	}
	return f, actual, nil
}

func transferVideo(s *platform.Server, ctx context.Context, c *TransferClient, m platform.Member, j cinemamodel.TransferJob, v cinemamodel.TransferFile, position int) error {
	source := platform.Digest("transfer/" + j.Collection + "/" + v.Name)
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var locked bool
	if e = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,9021))", source).Scan(&locked); e != nil {
		return e
	}
	if !locked {
		return cinemamodel.TransferUnavailable
	}
	a, e := transferActor(ctx, tx, m)
	if e != nil {
		return e
	}
	if c.Concealed {
		a.Proof = "vault"
	}
	var seen bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM media_sources WHERE owner=$1 AND app='cinema' AND source=$2)", a.ID, source).Scan(&seen); e != nil || seen {
		return e
	}
	f, info, e := openTransferVideo(c, j, v)
	if e != nil {
		return e
	}
	defer f.Close()
	header := make([]byte, min(int64(4096), v.Length))
	if _, e = f.ReadAt(header, 0); e != nil {
		return e
	}
	mime := cinemamodel.CinemaType("video", header, v.Length)
	if mime == "" {
		return cinemamodel.ErrUnsupportedTransfer
	}
	// An earlier client may already have imported this staged file.
	candidate := cinemamodel.CinemaFile(cinemamodel.CinemaSource{Name: cinemamodel.StagedPrefix + j.ID}, path.Base(j.Dir)+"/"+v.Name, info)
	prior, e := cinemamodel.CinemaMAC(m.ID, "upload", candidate.Fingerprint+":"+strconv.FormatInt(v.Length, 10))
	if e != nil {
		return e
	}
	var existing string
	e = tx.QueryRowContext(ctx, `SELECT id FROM cinema_objects WHERE owner=$1 AND concealed=$3 AND purpose='video'
 AND fingerprint=$2 AND NOT share AND state='ready' LIMIT 1`, m.ID, hex.EncodeToString(prior), c.Concealed).Scan(&existing)
	if e == nil {
		return cinemamodel.AttachVideo(ctx, tx, m.ID, j.Collection, source, existing, position)
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	title := cinemamodel.BoundedTitle(candidate.Title, 512)
	meta := cinemamodel.CinemaMeta{Title: title, Kind: "Home video", Age: 18}
	if dir := path.Dir(v.Name); dir != "." && len(dir) <= 1000 && (cinemamodel.SeasonPath.MatchString(dir) || strings.Contains(strings.ToLower(dir), "specials")) {
		meta.Folder = dir
		if slot, _ := cinemamodel.InferSlot(meta); slot.Episode > 0 {
			meta.Kind = "Episode"
			meta.Season = slot.Season
			meta.Episode = slot.Episode
		}
	}
	if season, episode := cinemamodel.EpisodeInfo(title); episode > 0 {
		meta.Kind = "Episode"
		meta.Season = season
		meta.Episode = episode
	} else if cinemamodel.CatalogYear.MatchString(title) && cinemamodel.CatalogRelease.MatchString(title) && !cinemamodel.CatalogFilename.MatchString(title) {
		// A year plus release format distinguishes a movie from a personal
		// recording. Keep ambiguous imports classified as home videos.
		meta.Kind = "Film"
	}
	// Reserve quota in a short transaction. No global upload lock is held
	// while encrypting a multi-gigabyte file.
	id, e := reserveTransfer(s, ctx, a, source, v.Length, meta)
	if e != nil {
		return e
	}
	defer func() {
		tx.Rollback()
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = s.Db.ExecContext(cleanup, "DELETE FROM cinema_objects WHERE id=$1 AND owner=$2 AND state='checking'", id, m.ID)
	}()
	var size int64
	if e = tx.QueryRowContext(ctx, "SELECT bytes FROM cinema_objects WHERE id=$1 AND owner=$2 AND state='checking' FOR UPDATE", id, m.ID).Scan(&size); e != nil {
		return e
	}
	hash := sha256.New()
	buf := make([]byte, cinemamodel.CinemaChunk)
	for offset := int64(0); offset < size; offset += cinemamodel.CinemaChunk {
		part := buf[:min(int64(len(buf)), size-offset)]
		if _, e = io.ReadFull(f, part); e != nil {
			return e
		}
		hash.Write(part)
		index := offset / cinemamodel.CinemaChunk
		encrypted, e := cinemamodel.CinemaPart(m.ID, c.Concealed, id, index, part, true)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO cinema_chunks(object_id,part,data) VALUES($1,$2,$3)", id, index, encrypted); e != nil {
			return e
		}
	}
	after, e := f.Stat()
	if e != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return platform.Missing
	}
	// A cancelled transfer, replaced source, changed selection or revoked
	// membership cannot become playable after an in-flight copy.
	updated, e := c.jobs(ctx, j.ID, false)
	if e != nil {
		return e
	}
	if len(updated) != 1 || !updated[0].Ready || updated[0].Collection != j.Collection || !slices.Equal(updated[0].Wanted, j.Wanted) || !slices.Equal(updated[0].Files, j.Files) {
		return platform.Missing
	}
	actor, e := transferActor(ctx, tx, m)
	if e != nil {
		return e
	}
	if actor.Quota > 0 && (a.Quota == 0 || actor.Quota < a.Quota) {
		return platform.Forbidden
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	e = tx.QueryRowContext(ctx, `SELECT id FROM cinema_objects WHERE owner=$1 AND concealed=$3 AND purpose='video'
 AND checksum=$2 AND NOT share AND state='ready' LIMIT 1 FOR SHARE`, m.ID, sum, c.Concealed).Scan(&existing)
	if e == nil {
		if _, e = tx.ExecContext(ctx, "DELETE FROM cinema_objects WHERE id=$1", id); e != nil {
			return e
		}
		id = existing
	} else if errors.Is(e, sql.ErrNoRows) {
		_, e = tx.ExecContext(ctx, `UPDATE cinema_objects SET state='ready',media_type=$2,received=bytes,checksum=$3,version=version+1,changed=clock_timestamp() WHERE id=$1 AND state='checking'`, id, mime, sum)
		if e != nil {
			return e
		}
	} else {
		return e
	}
	if !c.Concealed && id != existing {
		layout, err := cinemamodel.ReadLayout(ctx, tx, a)
		if err != nil {
			return err
		}
		if group := cinemamodel.PickShelf(layout.Groups, j.Collection); group != nil && group.Household {
			if _, err = tx.ExecContext(ctx, "UPDATE cinema_objects SET share=true WHERE owner=$1 AND id=$2 AND NOT concealed", m.ID, id); err != nil {
				return err
			}
		}
	}
	return cinemamodel.AttachVideo(ctx, tx, m.ID, j.Collection, source, id, position)
}

func reserveTransfer(s *platform.Server, ctx context.Context, a cinemamodel.CinemaActor, source string, size int64, meta cinemamodel.CinemaMeta) (string, error) {
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	fingerprint := "auto/" + source
	key, e := cinemamodel.CinemaMAC(a.ID, "upload", fingerprint+":"+strconv.FormatInt(size, 10))
	if e != nil {
		return "", e
	}
	// A crash rolls back all chunks. Remove just this source's old reservation.
	_, e = tx.ExecContext(ctx, "DELETE FROM cinema_objects WHERE owner=$1 AND state='checking' AND fingerprint=$2", a.ID, hex.EncodeToString(key))
	if e != nil {
		return "", e
	}
	result, e := CinemaBegin(ctx, tx, a, CinemaInput{Purpose: "video", Metadata: meta, Size: size, Fingerprint: fingerprint})
	if e != nil {
		return "", e
	}
	id := result.(platform.Fields)["id"].(string)
	_, e = tx.ExecContext(ctx, "UPDATE cinema_objects SET state='checking' WHERE id=$1", id)
	if e != nil {
		return "", e
	}
	return id, tx.Commit()
}
