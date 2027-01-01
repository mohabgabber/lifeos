package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var seasonEpisode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s([0-9]{1,4})[ ._-]*e|([0-9]{1,4})x|ep?(?:isode)?[ ._-]*)([0-9]{1,5})(?:[^0-9]|$)`)
var numberParts = regexp.MustCompile(`[0-9]+`)

func episodeInfo(name string) (int, int) {
	m := seasonEpisode.FindStringSubmatch(name)
	if len(m) == 0 {
		return 0, 0
	}
	season, _ := strconv.Atoi(m[1] + m[2])
	episode, _ := strconv.Atoi(m[3])
	return max(1, season), episode
}
func naturalVideoName(s string) string {
	return numberParts.ReplaceAllStringFunc(strings.ToLower(s), func(value string) string {
		v := strings.TrimLeft(value, "0")
		return fmt.Sprintf("%06d%s", len(v), v)
	})
}
func boundedTitle(name string, n int) string {
	name = strings.TrimSpace(strings.Map(func(ch rune) rune {
		if ch < 32 {
			return ' '
		}
		return ch
	}, name))
	if len(name) > n {
		name = name[:n]
		for !utf8.ValidString(name) {
			name = name[:len(name)-1]
		}
	}
	if name == "" {
		return "Untitled"
	}
	return name
}
func videoFiles(j transferJob) []transferFile {
	var files []transferFile
	for i, f := range j.Files {
		if i >= len(j.Wanted) || j.Wanted[i] != 1 || f.Completed != f.Length || f.Length <= 0 || !fs.ValidPath(f.Name) || strings.ContainsAny(f.Name, ":\\") {
			continue
		}
		if slices.Contains([]string{".mp4", ".mkv", ".mov", ".webm", ".ogv", ".m4v", ".avi"}, strings.ToLower(path.Ext(f.Name))) {
			files = append(files, f)
		}
	}
	sort.SliceStable(files, func(i, k int) bool {
		a, b := files[i].Name, files[k].Name
		x, y := episodeInfo(path.Base(a))
		u, v := episodeInfo(path.Base(b))
		if (y > 0) != (v > 0) {
			return y > 0
		}
		if x != u {
			return x < u
		}
		if y != v {
			return y < v
		}
		return naturalVideoName(a) < naturalVideoName(b)
	})
	return files
}

func (s *server) importCinemaTransfers(ctx context.Context) {
	m := member{ID: os.Getenv("LIFEOS_TRANSMISSION_MEMBER"), Role: os.Getenv("LIFEOS_TRANSMISSION_ROLE")}
	c := transferFor(cinemaActor{member: m, age: 18})
	if c == nil {
		return
	}
	vault := scopedTransfers(cinemaActor{member: m, age: 18, proof: "vault"})
	// Active copies hold a row lock. Reclaim reservations left behind by crashes.
	_, _ = s.db.ExecContext(ctx, "DELETE FROM cinema_objects WHERE id IN (SELECT id FROM cinema_objects WHERE state='checking' AND owner=$1 FOR UPDATE SKIP LOCKED)", m.ID)
	for ctx.Err() == nil {
		delay := 6 * time.Second
		if vault != nil {
			_ = s.scanCinemaTransfers(ctx, vault, m)
		}
		if s.scanCinemaTransfers(ctx, c, m) != nil {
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
func (s *server) scanCinemaTransfers(ctx context.Context, c *transferClient, m member) error {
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
			if c.rpc(ctx, "torrent-verify", transferArgs{"ids": []string{job.ID}}, nil) == nil {
				c.verifying[job.Collection] = now.Add(2 * time.Minute)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, e := s.db.QueryContext(ctx, `SELECT id FROM cinema_collections WHERE owner=$1 AND id=ANY($2) AND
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
		if e = s.addTransfer(ctx, c, m, full[0]); e != nil {
			phase := "retry"
			var p problem
			if errors.As(e, &p) && p.code == 413 {
				phase = "storage"
			}
			_, _ = s.db.ExecContext(ctx, "UPDATE cinema_collections SET phase=$3,changed=now() WHERE id=$1 AND owner=$2 AND phase<>'done'", brief.Collection, m.ID, phase)
		}
	}
	return s.cleanVerifiedTransfers(ctx, c, m, jobs)
}

func transferActor(ctx context.Context, tx *sql.Tx, m member) (cinemaActor, error) {
	a, e := backgroundMediaAccess(ctx, tx, m.ID, "cinema")
	if e != nil {
		return cinemaActor{}, e
	}
	if a.Role != m.Role {
		return cinemaActor{}, forbidden
	}
	return youtubeActor(a), nil
}
func (s *server) addTransfer(ctx context.Context, c *transferClient, m member, j transferJob) error {
	if !c.owns(j) || !j.Ready || j.Collection != collectionKey(j) {
		return forbidden
	}
	// Refuse overlapping jobs across API restarts and rolling deployments.
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = transferActor(ctx, tx, m); e != nil {
		return e
	}
	sealed, e := cinemaCrypt(m.ID, c.concealed, "collection/"+j.Collection, []byte(boundedTitle(j.Name, 1000)), true)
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
	files := videoFiles(j)
	skipped := 0
	var retry error
	for position, file := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e = s.transferVideo(ctx, c, m, j, file, position+1)
		if errors.Is(e, errUnsupportedTransfer) {
			skipped++
			continue
		}
		if errors.Is(e, fs.ErrNotExist) || errors.Is(e, missing) {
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
	if c.concealed {
		_, e = s.db.ExecContext(ctx, "UPDATE cinema_collections SET phase='done',skipped=$3,changed=clock_timestamp() WHERE id=$1 AND owner=$2", j.Collection, m.ID, skipped)
		return e
	}
	_, e = s.db.ExecContext(ctx, `WITH imported AS (
 UPDATE cinema_collections SET phase='done',skipped=$3,changed=clock_timestamp() WHERE id=$1 AND owner=$2 RETURNING owner,id
 ) INSERT INTO lifeos_notice(member,app,event,subject)
 SELECT owner,'cinema','complete',id FROM imported WHERE EXISTS(SELECT FROM cinema_collection_items WHERE collection=imported.id)
 ON CONFLICT DO NOTHING`, j.Collection, m.ID, skipped)
	return e
}

var errUnsupportedTransfer = errors.New("unsupported video container")

func openTransferVideo(c *transferClient, j transferJob, v transferFile) (*os.File, fs.FileInfo, error) {
	root, e := os.OpenRoot(c.stage)
	if e != nil {
		return nil, nil, e
	}
	defer root.Close()
	name := path.Base(j.Dir) + "/" + v.Name
	if !fs.ValidPath(name) || strings.ContainsAny(name, ":\\") {
		return nil, nil, forbidden
	}
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		info, e := root.Lstat(dir)
		if e != nil {
			return nil, nil, e
		}
		if !info.IsDir() {
			return nil, nil, errUnsupportedTransfer
		}
	}
	info, e := root.Lstat(name)
	if e != nil {
		return nil, nil, e
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errUnsupportedTransfer
	}
	if info.Size() != v.Length {
		return nil, nil, missing
	}
	f, e := root.Open(name)
	if e != nil {
		return nil, nil, e
	}
	actual, e := f.Stat()
	if e != nil || !os.SameFile(info, actual) || actual.Size() != v.Length {
		f.Close()
		return nil, nil, missing
	}
	return f, actual, nil
}

func (s *server) transferVideo(ctx context.Context, c *transferClient, m member, j transferJob, v transferFile, position int) error {
	source := digest("transfer/" + j.Collection + "/" + v.Name)
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var locked bool
	if e = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,9021))", source).Scan(&locked); e != nil {
		return e
	}
	if !locked {
		return transferUnavailable
	}
	a, e := transferActor(ctx, tx, m)
	if e != nil {
		return e
	}
	if c.concealed {
		a.proof = "vault"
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
	mime := cinemaType("video", header, v.Length)
	if mime == "" {
		return errUnsupportedTransfer
	}
	// An earlier client may already have imported this staged file.
	candidate := cinemaFile(cinemaSource{Name: stagedPrefix + j.ID}, path.Base(j.Dir)+"/"+v.Name, info)
	prior, e := cinemaMAC(m.ID, "upload", candidate.Fingerprint+":"+strconv.FormatInt(v.Length, 10))
	if e != nil {
		return e
	}
	var existing string
	e = tx.QueryRowContext(ctx, `SELECT id FROM cinema_objects WHERE owner=$1 AND concealed=$3 AND purpose='video'
 AND fingerprint=$2 AND NOT share AND state='ready' LIMIT 1`, m.ID, hex.EncodeToString(prior), c.concealed).Scan(&existing)
	if e == nil {
		return attachVideo(ctx, tx, m.ID, j.Collection, source, existing, position)
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	title := boundedTitle(candidate.Title, 512)
	meta := cinemaMeta{Title: title, Kind: "Home video", Age: 18}
	if dir := path.Dir(v.Name); dir != "." && len(dir) <= 1000 && (seasonPath.MatchString(dir) || strings.Contains(strings.ToLower(dir), "specials")) {
		meta.Folder = dir
		if slot, _ := inferSlot(meta); slot.Episode > 0 {
			meta.Kind = "Episode"
			meta.Season = slot.Season
			meta.Episode = slot.Episode
		}
	}
	if season, episode := episodeInfo(title); episode > 0 {
		meta.Kind = "Episode"
		meta.Season = season
		meta.Episode = episode
	} else if catalogYear.MatchString(title) && catalogRelease.MatchString(title) && !catalogFilename.MatchString(title) {
		// A year plus release format distinguishes a movie from a personal
		// recording. Keep ambiguous imports classified as home videos.
		meta.Kind = "Film"
	}
	// Reserve quota in a short transaction. No global upload lock is held
	// while encrypting a multi-gigabyte file.
	id, e := s.reserveTransfer(ctx, a, source, v.Length, meta)
	if e != nil {
		return e
	}
	defer func() {
		tx.Rollback()
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = s.db.ExecContext(cleanup, "DELETE FROM cinema_objects WHERE id=$1 AND owner=$2 AND state='checking'", id, m.ID)
	}()
	var size int64
	if e = tx.QueryRowContext(ctx, "SELECT bytes FROM cinema_objects WHERE id=$1 AND owner=$2 AND state='checking' FOR UPDATE", id, m.ID).Scan(&size); e != nil {
		return e
	}
	hash := sha256.New()
	buf := make([]byte, cinemaChunk)
	for offset := int64(0); offset < size; offset += cinemaChunk {
		part := buf[:min(int64(len(buf)), size-offset)]
		if _, e = io.ReadFull(f, part); e != nil {
			return e
		}
		hash.Write(part)
		index := offset / cinemaChunk
		encrypted, e := cinemaPart(m.ID, c.concealed, id, index, part, true)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO cinema_chunks(object_id,part,data) VALUES($1,$2,$3)", id, index, encrypted); e != nil {
			return e
		}
	}
	after, e := f.Stat()
	if e != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return missing
	}
	// A cancelled transfer, replaced source, changed selection or revoked
	// membership cannot become playable after an in-flight copy.
	updated, e := c.jobs(ctx, j.ID, false)
	if e != nil {
		return e
	}
	if len(updated) != 1 || !updated[0].Ready || updated[0].Collection != j.Collection || !slices.Equal(updated[0].Wanted, j.Wanted) || !slices.Equal(updated[0].Files, j.Files) {
		return missing
	}
	actor, e := transferActor(ctx, tx, m)
	if e != nil {
		return e
	}
	if actor.quota > 0 && (a.quota == 0 || actor.quota < a.quota) {
		return forbidden
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	e = tx.QueryRowContext(ctx, `SELECT id FROM cinema_objects WHERE owner=$1 AND concealed=$3 AND purpose='video'
 AND checksum=$2 AND NOT share AND state='ready' LIMIT 1 FOR SHARE`, m.ID, sum, c.concealed).Scan(&existing)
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
	if !c.concealed && id != existing {
		layout, err := readLayout(ctx, tx, a)
		if err != nil {
			return err
		}
		if group := pickShelf(layout.Groups, j.Collection); group != nil && group.Household {
			if _, err = tx.ExecContext(ctx, "UPDATE cinema_objects SET share=true WHERE owner=$1 AND id=$2 AND NOT concealed", m.ID, id); err != nil {
				return err
			}
		}
	}
	return attachVideo(ctx, tx, m.ID, j.Collection, source, id, position)
}

func (s *server) reserveTransfer(ctx context.Context, a cinemaActor, source string, size int64, meta cinemaMeta) (string, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	fingerprint := "auto/" + source
	key, e := cinemaMAC(a.ID, "upload", fingerprint+":"+strconv.FormatInt(size, 10))
	if e != nil {
		return "", e
	}
	// A crash rolls back all chunks. Remove just this source's old reservation.
	_, e = tx.ExecContext(ctx, "DELETE FROM cinema_objects WHERE owner=$1 AND state='checking' AND fingerprint=$2", a.ID, hex.EncodeToString(key))
	if e != nil {
		return "", e
	}
	result, e := cinemaBegin(ctx, tx, a, cinemaInput{Purpose: "video", Metadata: meta, Size: size, Fingerprint: fingerprint})
	if e != nil {
		return "", e
	}
	id := result.(fields)["id"].(string)
	_, e = tx.ExecContext(ctx, "UPDATE cinema_objects SET state='checking' WHERE id=$1", id)
	if e != nil {
		return "", e
	}
	return id, tx.Commit()
}

func attachVideo(ctx context.Context, tx *sql.Tx, owner, collection, source, id string, position int) error {
	var custom bool
	e := tx.QueryRowContext(ctx, "SELECT custom_order FROM cinema_collections WHERE owner=$1 AND id=$2 FOR UPDATE", owner, collection).Scan(&custom)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_collection_items(collection,item,position)
 SELECT $1,$2,CASE WHEN $3 THEN coalesce(max(position),0)+1 ELSE $4 END FROM cinema_collection_items WHERE collection=$1 ON CONFLICT DO NOTHING`, collection, id, custom, position)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO media_sources(owner,app,source,item) VALUES($1,'cinema',$2,$3) ON CONFLICT DO NOTHING`, owner, source, id)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "UPDATE cinema_collections SET revision=revision+1,changed=clock_timestamp() WHERE id=$1", collection)
	if e != nil {
		return e
	}
	return tx.Commit()
}
