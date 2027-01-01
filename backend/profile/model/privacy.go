package model

import (
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"time"
)

// Private categories are deliberately explicit. Never export another member's
// shared items, application credentials, internal state or hidden libraries.
func PrivacyScope(id string) (string, []string) {
	switch id {
	case "diary":
		return "diary", []string{"entry"}
	case "browser":
		return "daily", []string{"browser", "usage"}
	case "health":
		return "health", []string{"entry", "pantry"}
	case "mind":
		return "mind", dailymodel.MindKinds("mind")
	case "routes":
		return "daily", []string{"place"}
	case "planning":
		return "daily", []string{"task", "event", "appointment", "shift", "block", "plan", "grocery"}
	case "time":
		return "daily", []string{"work", "timeline", "completion"}
	case "wellbeing":
		return "daily", []string{"sleep", "activity", "measurement", "nutrition", "photo", "recipe", "training", "coffee", "medication"}
	case "reflections":
		return "daily", []string{"meditation", "reflection", "thought", "soundscape", "focus-log"}
	case "profile":
		return "health", []string{"coach-profile"}
	case "coaching":
		return "daily", []string{"coach-profile"}
	case "goals":
		return "health", []string{"goals", "goal-history", "planner"}
	case "photos":
		return "health", []string{healthmodel.PhotoKind}
	case "writing":
		return platform.MindJournal, dailymodel.MindKinds(platform.MindJournal)
	}
	return "", nil
}

// Keep an erasure boundary for automatic imports. For day totals the first
// safe cumulative sample starts on the next day. No raw content is retained.
func PrivacyCutoff(a platform.AppRequest, scope string) (int64, error) {
	var ms int64
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT coalesce((SELECT floor(extract(epoch from cleared)*1000)::bigint FROM lifeos_privacy_clear WHERE member=$1 AND scope=$2),0)", a.ID, scope).Scan(&ms)
	return ms, err
}

func PrivacyLock(a platform.AppRequest) error {
	// Same lock as Daily device imports, offline mutations and route edits.
	_, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID)
	return err
}

// Identifiers for retryable Journal drafts and Health entries are already
// opaque and member-bound. A deleted retry cannot be submitted as a new row.
func PrivacyErased(a platform.AppRequest, id string) (bool, error) {
	var erased bool
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_privacy_tombstone WHERE member=$1 AND app=$2 AND item=$3)", a.ID, a.App, id).Scan(&erased)
	return erased, err
}

func PrivacyClear(a platform.AppRequest, scope string, kinds []string) (int64, error) {
	if err := PrivacyLock(a); err != nil {
		return 0, err
	}
	if _, err := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_privacy_clear(member,scope) VALUES($1,$2) ON CONFLICT(member,scope) DO UPDATE SET cleared=clock_timestamp()", a.ID, scope); err != nil {
		return 0, err
	}
	if scope == "diary" || scope == "health" {
		if _, err := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_privacy_tombstone(member,app,item) SELECT owner,app,id FROM lifeos_item WHERE owner=$1 AND app=$2 AND audience='private' AND kind=ANY($3) ON CONFLICT DO NOTHING", a.ID, a.App, kinds); err != nil {
			return 0, err
		}
	}
	var extra int64
	if scope == "routes" {
		if err := a.Tx.QueryRowContext(a.Ctx, "SELECT count(*) FROM lifeos_route_day WHERE member=$1", a.ID).Scan(&extra); err != nil {
			return 0, err
		}
		if err := dailymodel.ClearRoutes(a); err != nil {
			return 0, err
		}
	}
	if scope == "diary" {
		for _, query := range []string{
			"DELETE FROM lifeos_listen WHERE member=$1 AND app='diary'",
			"DELETE FROM lifeos_listen_position WHERE member=$1 AND app='diary'",
			"DELETE FROM lifeos_item WHERE owner=$1 AND app='diary' AND audience='private' AND kind='media' AND parent IN (SELECT id FROM lifeos_item WHERE owner=$1 AND app='diary' AND audience='private' AND kind='entry')",
		} {
			if _, err := a.Tx.ExecContext(a.Ctx, query, a.ID); err != nil {
				return 0, err
			}
		}
	}
	// Saved links and reminders must not retain dangling personal references.
	if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_saved_reference r USING lifeos_item i WHERE r.member=$1 AND r.app=$2 AND i.app=r.app AND i.owner=r.member AND i.id=r.item AND i.audience='private' AND i.kind=ANY($3)", a.ID, a.App, kinds); err != nil {
		return 0, err
	}
	if a.App == "daily" {
		// A summary can reference several items. Only unlink this category and
		// remove a notice if all of its links were in the deletion.
		_, err := a.Tx.ExecContext(a.Ctx, `WITH gone AS (
		DELETE FROM lifeos_notice_link l USING lifeos_notice n, lifeos_item i
		WHERE n.id=l.notice AND n.member=$1 AND n.app='daily' AND i.owner=n.member
		AND i.app=n.app AND i.audience='private' AND i.kind=ANY($2)
		AND l.item=encode(sha256(convert_to(i.id,'UTF8')),'hex')
		RETURNING l.notice,l.item
	)
	DELETE FROM lifeos_notice n WHERE n.member=$1 AND n.app='daily' AND n.id IN (SELECT notice FROM gone)
	AND NOT EXISTS(SELECT 1 FROM lifeos_notice_link l WHERE l.notice=n.id
	AND NOT EXISTS(SELECT 1 FROM gone g WHERE g.notice=l.notice AND g.item=l.item))`, a.ID, kinds)
		if err != nil {
			return 0, err
		}
	}
	result, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app=$1 AND owner=$2 AND audience='private' AND kind=ANY($3)", a.App, a.ID, kinds)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err = dailymodel.InvalidateBriefs(a); err != nil {
		return 0, err
	}
	return n + extra, nil
}

var PrivacyExports = make(chan struct{}, 3)

type PrivacyStream struct {
	W       http.ResponseWriter `json:"-"`
	Session platform.AppSession `json:"-"`
	Scope   string              `json:"-"`
	Started bool                `json:"-"`
}

func (p *PrivacyStream) Write(b []byte) (int, error) {
	if err := p.Session.Check(); err != nil {
		return 0, err
	}
	if !p.Started {
		p.W.Header().Set("Content-Type", "application/zip")
		p.W.Header().Set("Content-Disposition", "attachment; filename=lifeos-"+p.Scope+".zip")
		p.Started = true
	}
	_ = http.NewResponseController(p.W).SetWriteDeadline(time.Now().Add(90 * time.Second))
	return p.W.Write(b)
}
