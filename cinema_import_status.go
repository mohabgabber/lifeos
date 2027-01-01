package main

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// Release notes bundled by a torrent are staging metadata. Do not let them
// pin a multi-gigabyte video forever. Keep subtitles, artwork, other extras,
// partially downloaded files and unselected files for explicit review.
func stagedVideos(j transferJob) (transferJob, bool) {
	if !j.Ready || len(j.Files) != len(j.Wanted) {
		return j, false
	}
	files := make([]transferFile, 0, len(j.Files))
	for i, f := range j.Files {
		if j.Wanted[i] != 1 || f.Length < 0 || f.Completed != f.Length || !fs.ValidPath(f.Name) || strings.ContainsAny(f.Name, ":\\") {
			return j, false
		}
		if f.Length <= 64<<10 && strings.EqualFold(path.Ext(f.Name), ".nfo") {
			continue
		}
		files = append(files, f)
	}
	j.Files = files
	j.Wanted = j.Wanted[:len(files)]
	return j, len(files) > 0 && len(videoFiles(j)) == len(files)
}

func cleanupManifest(j transferJob) bool {
	_, ok := stagedVideos(j)
	return ok
}
func transferOutcomes(ctx context.Context, tx *sql.Tx, owner string, hidden bool, j *transferJob) error {
	if !j.Ready || len(j.Files) == 0 {
		return nil
	}
	sources := make([]string, len(j.Files))
	for i, f := range j.Files {
		sources[i] = digest("transfer/" + j.Collection + "/" + f.Name)
	}
	rs, e := tx.QueryContext(ctx, `SELECT m.source,o.bytes FROM media_sources m JOIN cinema_objects o ON o.owner=m.owner AND o.id=m.item AND o.concealed=$3
 WHERE m.app='cinema' AND m.owner=$1 AND m.source=ANY($2) AND o.state='ready' AND o.purpose='video' AND o.bytes=o.received AND o.checksum<>'' FOR SHARE OF o`, owner, sources, hidden)
	if e != nil {
		return e
	}
	defer rs.Close()
	ready := map[string]int64{}
	for rs.Next() {
		var source string
		var n int64
		if e = rs.Scan(&source, &n); e != nil {
			return e
		}
		ready[source] = n
	}
	if rs.Err() != nil {
		return rs.Err()
	}
	videos := map[string]bool{}
	for _, v := range videoFiles(*j) {
		videos[v.Name] = true
	}
	j.Outcomes = make([]string, len(j.Files))
	j.Selected = len(videos)
	for i, f := range j.Files {
		state := "Queued for import"
		switch {
		case i >= len(j.Wanted) || j.Wanted[i] != 1:
			state = "Not selected"
		case !videos[f.Name]:
			state = "Not a supported video"
		case ready[sources[i]] == f.Length:
			state = "In library"
		case j.Phase == "done":
			state = "Not imported or removed"
		case j.Phase == "storage":
			state = "Waiting for space"
		case j.Phase == "retry":
			state = "Waiting for retry"
		}
		j.Outcomes[i] = state
	}
	return nil
}
func (c *transferClient) configureCleanup(ctx context.Context, tx *sql.Tx, a cinemaActor, t transferAction) (any, error) {
	jobs, e := c.jobs(ctx, t.ID, false)
	if e != nil {
		return nil, e
	}
	if len(jobs) != 1 || jobs[0].ID != t.ID {
		return nil, missing
	}
	j := jobs[0]
	if t.Action != "keep" && (!t.Confirm || len(j.Files) == 0) {
		return nil, bad("Review files and confirm temporary cleanup")
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_stage_cleanup(owner,collection,keep_files) VALUES($1,$2,$3) ON CONFLICT(owner,collection) DO UPDATE SET keep_files=excluded.keep_files`, a.ID, j.Collection, t.Action == "keep")
	return done, e
}
func (s *server) cleanVerifiedTransfers(ctx context.Context, c *transferClient, m member, jobs []transferJob) error {
	ids := []string{}
	for _, j := range jobs {
		if j.Ready {
			ids = append(ids, j.Collection)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rs, err := s.db.QueryContext(ctx, `SELECT c.id FROM cinema_collections c WHERE c.owner=$1 AND c.id=ANY($2) AND c.phase='done' AND c.skipped=0 AND NOT EXISTS(SELECT FROM cinema_stage_cleanup p WHERE p.owner=c.owner AND p.collection=c.id AND p.keep_files)`, m.ID, ids)
	if err != nil {
		return err
	}
	approved := map[string]bool{}
	for rs.Next() {
		var id string
		if err = rs.Scan(&id); err != nil {
			rs.Close()
			return err
		}
		approved[id] = true
	}
	rs.Close()
	if rs.Err() != nil {
		return rs.Err()
	}
	for _, v := range jobs {
		if !v.Ready || !approved[v.Collection] {
			continue
		}
		if e := s.releaseStagedJob(ctx, c, m, v); e != nil {
			return e
		}
	}
	return nil
}
func (s *server) releaseStagedJob(ctx context.Context, c *transferClient, m member, brief transferJob) error {
	full, e := c.jobs(ctx, brief.ID, false)
	if e != nil {
		return e
	}
	if len(full) != 1 || full[0].Collection != brief.Collection {
		return nil
	}
	j, eligible := stagedVideos(full[0])
	if !eligible {
		return nil
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = transferActor(ctx, tx, m); e != nil {
		return e
	}
	// Lock the preference, including the default, until the daemon acknowledges removal.
	if _, e = tx.ExecContext(ctx, "INSERT INTO cinema_stage_cleanup(owner,collection) VALUES($1,$2) ON CONFLICT DO NOTHING", m.ID, j.Collection); e != nil {
		return e
	}
	var ok bool
	e = tx.QueryRowContext(ctx, `SELECT true FROM cinema_stage_cleanup p JOIN cinema_collections c ON c.id=p.collection AND c.owner=p.owner WHERE p.owner=$1 AND p.collection=$2 AND NOT p.keep_files AND c.phase='done' AND c.skipped=0 FOR UPDATE`, m.ID, j.Collection).Scan(&ok)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	if e = transferOutcomes(ctx, tx, m.ID, c.concealed, &j); e != nil {
		return e
	}
	if len(j.Outcomes) != len(j.Files) || slices.ContainsFunc(j.Outcomes, func(state string) bool { return state != "In library" }) {
		return nil
	}
	if e = c.rpc(ctx, "torrent-remove", transferArgs{"ids": []string{j.ID}, "delete-local-data": true}, nil); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM cinema_stage_cleanup WHERE owner=$1 AND collection=$2", m.ID, j.Collection); e != nil {
		return e
	}
	return tx.Commit()
}
