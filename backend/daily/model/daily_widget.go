package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
	"time"
)

var widgetSources = map[string]string{
	"Steps": "health", "Water": "health", "Sleep": "health", "Focus": "mind",
	"Planner": "daily", "Routine": "daily", "Usage": "daily",
}

type WidgetSelection struct {
	Cards []string `json:"cards"`
	Zone  string   `json:"zone"`
}

func WidgetAccess(s *platform.Server, a platform.AppRequest, cards []string) (DailyAccess, []string, error) {
	if a.Protected || a.Check() != nil {
		return nil, nil, platform.Forbidden
	}
	allowed := DailyAccess{"daily": a}
	result := []string{}
	for _, key := range cards {
		source, ok := widgetSources[key]
		if !ok || slices.Contains(result, key) {
			return nil, nil, platform.Bad("Choose distinct widget figures")
		}
		if _, ok = allowed[source]; !ok {
			gate, e := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: source})
			if e != nil {
				return nil, nil, e
			}
			if gate.Protected || gate.Check() != nil {
				continue
			}
			allowed[source] = platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: gate}
		}
		result = append(result, key)
	}
	return allowed, result, nil
}

func WidgetSettings(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in WidgetSelection
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if len(in.Cards) == 0 {
		_, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_daily_widget WHERE session_key=$1", a.Session)
		return platform.Done, e
	}
	if _, e := time.LoadLocation(in.Zone); e != nil || in.Zone == "" || in.Zone == "Local" || len(in.Cards) > 3 {
		return nil, platform.Bad("Choose up to three figures and a valid time zone")
	}
	_, cards, e := WidgetAccess(s, a, in.Cards)
	if e != nil {
		return nil, e
	}
	if len(cards) != len(in.Cards) {
		return nil, platform.Forbidden
	}
	token := platform.RandomID()
	proof := platform.Digest("daily-widget/" + token)
	raw, e := json.Marshal(in)
	if e != nil {
		return nil, e
	}
	sealed, e := platform.AppSeal("daily", a.ID, "widget/"+proof, raw, true)
	if e != nil {
		return nil, e
	}
	_, e = a.Tx.ExecContext(a.Ctx, `INSERT INTO lifeos_daily_widget(session_key,proof,selection) VALUES ($1,$2,$3)
 ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof,selection=excluded.selection,last_read=NULL`, a.Session, proof, sealed)
	if e != nil {
		return nil, e
	}
	return platform.Fields{"ticket": token}, nil
}

// Only private records for the requested fields. Do not load attachments,
// the journal, other members' records, or unrelated app settings.
func WidgetRows(a platform.AppRequest, kinds []string, visit func(platform.AppItem) error) error {
	if len(kinds) == 0 {
		return nil
	}
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.audience='private' AND i.kind=ANY($3) ORDER BY i.id", a.App, a.ID, kinds)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, e := a.ReadItem(rows)
		if e != nil {
			return e
		}
		if e = visit(x); e != nil {
			return e
		}
	}
	return rows.Err()
}
