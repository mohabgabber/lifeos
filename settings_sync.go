package main

import (
	"context"
	"database/sql"
	"time"
)

// The receipt commits with its mutation. At most one anonymous timestamp
// per transaction, even for imports. Service jobs do not count as devices.
func (a appRequest) writeReceipt() error {
	if a.Session == "" {
		return nil
	}
	_, err := a.tx.ExecContext(a.ctx, `INSERT INTO lifeos_sync_event(session_key)
 SELECT digest FROM sessions WHERE digest=$1 AND member=$2 AND expires>now()
 ON CONFLICT DO NOTHING`, a.Session, a.ID)
	return err
}

func syncDevices(ctx context.Context, tx *sql.Tx, member, session string) ([]fields, error) {
	rows, e := tx.QueryContext(ctx, `SELECT s.digest=$2,coalesce(nullif(d.nickname,''),nullif(d.client,''),nullif(d.label,''),'Other session'),d.last_seen,
 (SELECT max(received) FROM lifeos_sync_event WHERE session_key=s.digest AND received>=now()-interval '30 days'),
 (SELECT count(*) FROM lifeos_sync_event WHERE session_key=s.digest AND received>=now()-interval '24 hours')
 FROM sessions s LEFT JOIN lifeos_device d ON d.session_key=s.digest WHERE s.member=$1 AND s.expires>now()
 ORDER BY s.digest=$2 DESC,d.last_seen DESC NULLS LAST LIMIT 40`, member, session)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []fields{}
	for rows.Next() {
		var here bool
		var name string
		var seen, received sql.NullTime
		var count int
		if e = rows.Scan(&here, &name, &seen, &received, &count); e != nil {
			return nil, e
		}
		row := fields{"name": name, "here": here, "count": count, "online": here || seen.Valid && time.Since(seen.Time) < 6*time.Minute}
		if seen.Valid {
			row["seen"] = seen.Time
		}
		if received.Valid {
			row["received"] = received.Time
		}
		list = append(list, row)
	}
	return list, rows.Err()
}
