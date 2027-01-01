package cinema

import (
	"bytes"
	"context"
	"database/sql"
	cinemamodel "lifeos/backend/cinema/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
)

func saveCollectionCover(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, id string, raw []byte) error {
	var cover []byte
	if len(raw) > 0 {
		photo, _, err := healthmodel.PreparePhoto(bytes.NewReader(raw), 1440, 0)
		if err != nil {
			return err
		}
		cover, err = cinemamodel.CinemaCrypt(a.ID, false, "cover/"+id, photo, true)
		if err != nil {
			return err
		}
		if a.Quota > 0 {
			var used, old int64
			if err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(bytes) FILTER(WHERE owner=$1),0),
    (SELECT coalesce(octet_length(cover),0) FROM cinema_collections WHERE id=$2 AND owner=$1) FROM cinema_storage`, a.ID, id).Scan(&used, &old); err != nil {
				return err
			}
			delta := int64(len(cover)) - old
			if delta > 0 && used+delta > int64(a.Quota)<<20 {
				return platform.Problem{Code: 413, Text: "Cinema storage limit reached"}
			}
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE cinema_collections SET cover=$3 WHERE id=$1 AND owner=$2", id, a.ID, cover)
	return err
}

func (c *TransferClient) TransferRequest(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, t cinemamodel.TransferAction) (any, error) {
	if t.Action == "cleanup" || t.Action == "keep" {
		return c.configureCleanup(ctx, tx, a, t)
	}
	if t.Action == "changes" {
		n, e := cinemamodel.CollectionRevision(ctx, tx, a)
		return platform.Fields{"revision": n}, e
	}
	// Selection changes can add more videos to an existing collection.
	if t.Action == "resume" || t.Action == "verify" {
		jobs, e := c.jobs(ctx, t.ID, true)
		if e != nil {
			return nil, e
		}
		if len(jobs) != 1 {
			return nil, platform.Missing
		}
		if _, e = tx.ExecContext(ctx, "UPDATE cinema_collections SET phase='adding' WHERE owner=$1 AND id=$2", a.ID, jobs[0].Collection); e != nil {
			return nil, e
		}
	}
	result, e := c.Manage(ctx, t)
	if e != nil || (t.Action != "list" && t.Action != "progress") {
		return result, e
	}
	jobs := result.(cinemamodel.TransferArgs)["jobs"].([]cinemamodel.TransferJob)
	ids := []string{}
	for i := range jobs {
		ids = append(ids, jobs[i].Collection)
		if jobs[i].Ready {
			jobs[i].Phase = "adding"
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	rows, e := tx.QueryContext(ctx, `SELECT c.id,c.phase,c.skipped,count(o.id),greatest(0,ceil(extract(epoch FROM c.changed+interval '2 minutes'-now())))::integer FROM cinema_collections c
 LEFT JOIN cinema_collection_items i ON i.collection=c.id LEFT JOIN cinema_objects o ON o.id=i.item AND o.state='ready'
 WHERE c.owner=$1 AND c.id=ANY($2) GROUP BY c.id`, a.ID, ids)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, phase string
		var skipped, count, retryIn int
		if e = rows.Scan(&id, &phase, &skipped, &count, &retryIn); e != nil {
			return nil, e
		}
		for i := range jobs {
			if jobs[i].Collection == id {
				jobs[i].Phase = phase
				jobs[i].Imported = count
				jobs[i].Skipped = skipped
				if phase == "storage" || phase == "retry" {
					jobs[i].RetryIn = retryIn
				}
			}
		}
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	opts, e := tx.QueryContext(ctx, "SELECT collection FROM cinema_stage_cleanup WHERE owner=$1 AND collection=ANY($2) AND keep_files", a.ID, ids)
	if e != nil {
		return nil, e
	}
	kept := map[string]bool{}
	for opts.Next() {
		var id string
		if e = opts.Scan(&id); e != nil {
			opts.Close()
			return nil, e
		}
		kept[id] = true
	}
	opts.Close()
	if e = opts.Err(); e != nil {
		return nil, e
	}
	for i := range jobs {
		jobs[i].AutoClean = !kept[jobs[i].Collection]
		if e = cinemamodel.TransferOutcomes(ctx, tx, a.ID, c.Concealed, &jobs[i]); e != nil {
			return nil, e
		}
	}
	return result, nil
}
