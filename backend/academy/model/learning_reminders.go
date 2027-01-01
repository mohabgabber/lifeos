package model

import (
	"context"
	"encoding/json"
	"lifeos/backend/internal/platform"
	"log"
	"time"
)

// Only opaque course IDs and times leave encrypted progress. Lessons due at
// the same time share a row. Retain sent timestamps to avoid repeat alerts.
func StudyTimes(a platform.AppRequest, id string, c LearnCourse, p LearnProgress) error {
	times := make([]time.Time, 0, len(p.Remind))
	for _, lesson := range c.Lessons {
		if at := p.Remind[lesson.ID]; at > 0 && !p.Done[lesson.ID] {
			times = append(times, time.UnixMilli(at))
		}
	}
	_, err := a.Tx.ExecContext(a.Ctx, `WITH obsolete AS (
 DELETE FROM lifeos_study_due WHERE item=$1 AND NOT (due=ANY($2::timestamptz[]))
 )
 INSERT INTO lifeos_study_due(item,due) SELECT $1,unnest($2::timestamptz[])
 ON CONFLICT DO NOTHING`, id, times)
	return err
}

// Course revisions can remove lessons. Keep the learner's personal notes
// intact, but cancel any outstanding alerts for lessons that disappeared.
func ReviseStudyTimes(a platform.AppRequest, id string, c LearnCourse) error {
	state, err := a.Personal("progress", id)
	if err != nil || state.Version == 0 {
		return err
	}
	var p LearnProgress
	if err = json.Unmarshal(state.Data, &p); err != nil {
		return err
	}
	valid := make(map[string]bool, len(c.Lessons))
	for _, l := range c.Lessons {
		valid[l.ID] = true
	}
	changed := false
	for key := range p.Remind {
		if !valid[key] || p.Done[key] {
			delete(p.Remind, key)
			changed = true
		}
	}
	if changed {
		if _, err = a.Save(state, p); err != nil {
			return err
		}
	}
	return StudyTimes(a, id, c, p)
}

// Decorate one catalog page with the next study time, without reading
// each course's notes or rewriting the versioned header.
func StudyCatalog(a platform.AppRequest, items []platform.AppItem) error {
	ids := make([]string, 0, len(items))
	index := map[string]int{}
	for i, item := range items {
		if item.Owned && item.Kind == "course" {
			ids = append(ids, item.ID)
			index[item.ID] = i
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := a.Tx.QueryContext(a.Ctx, "SELECT item,min(due) FROM lifeos_study_due WHERE item=ANY($1) GROUP BY item", ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var due time.Time
		if err = rows.Scan(&id, &due); err != nil {
			return err
		}
		x := &items[index[id]]
		var h LearnHeader
		if err = json.Unmarshal(x.Data, &h); err != nil {
			return err
		}
		h.Reminder = due.UnixMilli()
		if x.Data, err = json.Marshal(h); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Claim and publish in one transaction. Workers never need an app grant,
// encryption key, lesson identifier or access to any course content.
func StudyDue(s *platform.Server, ctx context.Context, now time.Time) error {
	_, err := s.Db.ExecContext(ctx, `WITH ready AS (
 SELECT d.item, d.due, i.owner FROM lifeos_study_due d
 JOIN lifeos_item i ON i.app=d.app AND i.id=d.item AND i.kind='course' AND i.audience='private'
 JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.member=i.owner AND p.app=i.app
 WHERE NOT d.sent AND d.due<=$1 AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))
 ORDER BY d.due LIMIT 200 FOR UPDATE OF i,d SKIP LOCKED
 ), claimed AS (
 UPDATE lifeos_study_due d SET sent=true FROM ready r
 WHERE d.item=r.item AND d.due=r.due RETURNING r.owner,d.due
 )
 INSERT INTO lifeos_notice(member,app,event,subject,created)
 SELECT owner,'learning','study-reminder',floor(extract(epoch FROM due)/300)::bigint::text,min(due)
 FROM claimed WHERE due>$1::timestamptz - interval '90 days'
 GROUP BY owner,floor(extract(epoch FROM due)/300) ORDER BY min(due)
 ON CONFLICT DO NOTHING`, now)
	return err
}

func StudyWorker(s *platform.Server, ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := StudyDue(s, ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Print("Study reminders deferred")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
