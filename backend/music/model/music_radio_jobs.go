package model

import (
	"context"
	"lifeos/backend/internal/platform"
	"time"
)

func RadioJobs(a platform.AppRequest) (any, error) {
	rows, e := a.Tx.QueryContext(a.Ctx, "SELECT j.id,j.station,j.kind,j.due,j.minutes,j.state,j.bytes,j.result,i.payload FROM radio_job j JOIN lifeos_item i ON i.app='music' AND i.id=j.station AND i.owner=j.owner AND i.kind='station' WHERE j.owner=$1 ORDER BY j.due DESC LIMIT 150", a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	jobs := []platform.Fields{}
	for rows.Next() {
		var id, station, kind, state, result string
		var at time.Time
		var minutes int
		var size int64
		var sealed []byte
		if e = rows.Scan(&id, &station, &kind, &at, &minutes, &state, &size, &result, &sealed); e != nil {
			return nil, e
		}
		if radioJobExcluded(a.ID, station, sealed) {
			continue
		}
		jobs = append(jobs, platform.Fields{"id": id, "station": station, "kind": kind, "at": at.UnixMilli(), "minutes": minutes, "state": state, "bytes": size, "result": result})
	}
	return platform.Fields{"jobs": jobs}, rows.Err()
}

const AllowedRadio = ` FROM radio_job j JOIN lifeos_item i ON i.id=j.station AND i.app='music' AND i.owner=j.owner AND i.kind='station'
 JOIN members m ON m.id=j.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=j.owner
 LEFT JOIN lifeos_app_policy p ON p.app='music' AND p.member=j.owner
 WHERE NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true)) `

func radioJobExcluded(owner, id string, sealed []byte) bool {
	data, e := platform.AppSeal("music", owner, "item/"+id+"/station", sealed, false)
	return e != nil || UnavailableStation(platform.AppItem{Kind: "station", Data: data})
}

// Filter previously scheduled jobs before creating notices or opening streams.
// Keep existing station records and completed audio.
func FilterDueRadio(s *platform.Server, ctx context.Context, cutoff time.Time) error {
	rows, e := s.Db.QueryContext(ctx, "SELECT j.id,j.owner,j.station,i.payload"+AllowedRadio+"AND j.state='scheduled' AND j.due<=$1", cutoff)
	if e != nil {
		return e
	}
	defer rows.Close()
	var cancel []string
	for rows.Next() {
		var id, owner, station string
		var sealed []byte
		if e = rows.Scan(&id, &owner, &station, &sealed); e != nil {
			return e
		}
		if radioJobExcluded(owner, station, sealed) {
			cancel = append(cancel, id)
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if len(cancel) > 0 {
		_, e = s.Db.ExecContext(ctx, "UPDATE radio_job SET state='cancelled' WHERE id=ANY($1) AND state='scheduled'", cancel)
	}
	return e
}
