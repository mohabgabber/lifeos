package service

import (
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"slices"
)

func mixFlow(a platform.AppRequest, in MusicInput) (any, error) {
	if len(in.IDs) < 1 || len(in.IDs) > 500 || !slices.Contains([]string{"smooth", "workout", "harmonic"}, in.Event) {
		return nil, platform.Bad("Choose a transition style")
	}
	rows, e := a.Tx.QueryContext(a.Ctx, `SELECT i.id,m.bpm,m.energy,m.pitch FROM lifeos_item i JOIN members o ON i.owner=o.id AND o.active
 JOIN lifeos_file f ON f.app=i.app AND f.item=i.id AND f.slot='original' JOIN music_sonic m ON m.file_id=f.id
 WHERE i.app='music' AND i.kind='track' AND (i.owner=$1 OR i.audience='household') AND i.id=ANY($2) AND m.energy>0`, a.ID, in.IDs)
	if e != nil {
		return nil, e
	}
	profiles := map[string]musicmodel.SonicProfile{}
	for rows.Next() {
		var id string
		var p musicmodel.SonicProfile
		if e = rows.Scan(&id, &p.Bpm, &p.Energy, &p.Pitch); e != nil {
			rows.Close()
			return nil, e
		}
		profiles[id] = p
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	// Group heartbeats into visits. Only repeatedly short listens count.
	rows, e = a.Tx.QueryContext(a.Ctx, `WITH beats AS(SELECT item,seconds,at_time,lag(at_time) OVER (PARTITION BY item ORDER BY at_time) AS previous FROM music_listens WHERE member=$1 AND item=ANY($2) AND at_time>now()-interval '90 days'),
 visits AS(SELECT *,sum(CASE WHEN previous IS NULL OR at_time-previous>interval '140 seconds' THEN 1 ELSE 0 END) OVER(PARTITION BY item ORDER BY at_time) AS visit FROM beats),
 durations AS(SELECT item,visit,sum(seconds) AS duration FROM visits GROUP BY item,visit)
 SELECT item FROM durations GROUP BY item HAVING count(*)>=3 AND avg((duration<15)::int)>=0.67`, a.ID, in.IDs)
	if e != nil {
		return nil, e
	}
	skip := map[string]bool{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		skip[id] = true
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	sequence := musicmodel.FlowOrder(in.IDs, profiles, skip, in.Event)
	return platform.Fields{"ids": sequence, "measured": len(profiles), "skipped": len(skip)}, nil
}
