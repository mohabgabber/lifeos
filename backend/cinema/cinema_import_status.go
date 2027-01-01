package cinema

import (
	"context"
	"database/sql"
	"errors"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"slices"
)

func (c *TransferClient) configureCleanup(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, t cinemamodel.TransferAction) (any, error) {
	jobs, e := c.jobs(ctx, t.ID, false)
	if e != nil {
		return nil, e
	}
	if len(jobs) != 1 || jobs[0].ID != t.ID {
		return nil, platform.Missing
	}
	j := jobs[0]
	if t.Action != "keep" && (!t.Confirm || len(j.Files) == 0) {
		return nil, platform.Bad("Review files and confirm temporary cleanup")
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_stage_cleanup(owner,collection,keep_files) VALUES($1,$2,$3) ON CONFLICT(owner,collection) DO UPDATE SET keep_files=excluded.keep_files`, a.ID, j.Collection, t.Action == "keep")
	return platform.Done, e
}

func CleanVerifiedTransfers(s *platform.Server, ctx context.Context, c *TransferClient, m platform.Member, jobs []cinemamodel.TransferJob) error {
	ids := []string{}
	for _, j := range jobs {
		if j.Ready {
			ids = append(ids, j.Collection)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rs, err := s.Db.QueryContext(ctx, `SELECT c.id FROM cinema_collections c WHERE c.owner=$1 AND c.id=ANY($2) AND c.phase='done' AND c.skipped=0 AND NOT EXISTS(SELECT FROM cinema_stage_cleanup p WHERE p.owner=c.owner AND p.collection=c.id AND p.keep_files)`, m.ID, ids)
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
		if e := releaseStagedJob(s, ctx, c, m, v); e != nil {
			return e
		}
	}
	return nil
}

func releaseStagedJob(s *platform.Server, ctx context.Context, c *TransferClient, m platform.Member, brief cinemamodel.TransferJob) error {
	full, e := c.jobs(ctx, brief.ID, false)
	if e != nil {
		return e
	}
	if len(full) != 1 || full[0].Collection != brief.Collection {
		return nil
	}
	j, eligible := cinemamodel.StagedVideos(full[0])
	if !eligible {
		return nil
	}
	tx, e := s.Db.BeginTx(ctx, nil)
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
	if e = cinemamodel.TransferOutcomes(ctx, tx, m.ID, c.Concealed, &j); e != nil {
		return e
	}
	if len(j.Outcomes) != len(j.Files) || slices.ContainsFunc(j.Outcomes, func(state string) bool { return state != "In library" }) {
		return nil
	}
	if e = c.rpc(ctx, "torrent-remove", cinemamodel.TransferArgs{"ids": []string{j.ID}, "delete-local-data": true}, nil); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM cinema_stage_cleanup WHERE owner=$1 AND collection=$2", m.ID, j.Collection); e != nil {
		return e
	}
	return tx.Commit()
}
