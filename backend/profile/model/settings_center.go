package model

import (
	"database/sql"
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"slices"
	"time"
)

const CenterSchema = `
CREATE TABLE IF NOT EXISTS lifeos_sync_event(
 session_key text REFERENCES sessions(digest) ON DELETE CASCADE,
 received timestamptz NOT NULL DEFAULT transaction_timestamp(),
 PRIMARY KEY(session_key,received)
);
CREATE INDEX IF NOT EXISTS lifeos_sync_age ON lifeos_sync_event(received);
ALTER TABLE lifeos_device ADD COLUMN IF NOT EXISTS nickname text NOT NULL DEFAULT '';
ALTER TABLE lifeos_device ADD COLUMN IF NOT EXISTS client text NOT NULL DEFAULT '';
ALTER TABLE lifeos_device ADD COLUMN IF NOT EXISTS last_seen timestamptz;
CREATE TABLE IF NOT EXISTS lifeos_delivery(member text REFERENCES members(id) ON DELETE CASCADE,
 app text,event text,channels jsonb NOT NULL,PRIMARY KEY(member,app,event));
CREATE TABLE IF NOT EXISTS lifeos_usage_point(member text REFERENCES members(id) ON DELETE CASCADE,
 app text,day date DEFAULT current_date,used bigint NOT NULL,PRIMARY KEY(member,app,day));
`

type NotificationRule struct {
	Web      bool   `json:"web"`
	Android  bool   `json:"android"`
	Windows  bool   `json:"windows"`
	Priority string `json:"priority"`
	Group    bool   `json:"group"`
}

func AppFamily(id string) string {
	switch id {
	case "research":
		return "learning"
	case "atlas":
		return "hobbies"
	case "mesh":
		return "shield"
	case "mind", "mind-journal":
		return "health"
	}
	return id
}

// Only return operational metadata for this member. Do not expose subscription
// URLs, source names, imported activity, Google grants or provider usernames.
func IntegrationStatus(s *platform.Server, a platform.AppRequest) ([]platform.Fields, error) {
	out := []platform.Fields{}
	add := func(app, label, status, detail, action string, at time.Time) {
		row := platform.Fields{"app": app, "label": label, "status": status, "detail": detail, "action": action}
		if !at.IsZero() {
			row["last"] = at
		}
		out = append(out, row)
	}
	switch a.App {
	case "daily":
		health, err := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "health"})
		if err != nil {
			return nil, err
		}
		allowHealth := health.Check() == nil
		active := map[string]bool{}
		rows, err := a.Tx.QueryContext(a.Ctx, `SELECT d.selection,d.proof,coalesce(l.client,'') FROM lifeos_daily_device d JOIN sessions s ON s.digest=d.session_key LEFT JOIN lifeos_device l ON l.session_key=s.digest WHERE s.member=$1 AND s.expires>now()`, a.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var raw []byte
			var proof, device string
			if err = rows.Scan(&raw, &proof, &device); err != nil {
				rows.Close()
				return nil, err
			}
			clear, e := platform.AppSeal("daily", a.ID, "device/"+proof, raw, false)
			var selection dailymodel.DailyEnrollment
			if e != nil || json.Unmarshal(clear, &selection) != nil {
				continue
			}
			for _, source := range selection.Sources {
				if source == "usage" {
					active[device] = true
				}
				if source == "browser" {
					active["Chrome"] = true
				}
				if slices.Contains([]string{"training", "rest", "vitals", "recovery"}, source) {
					active["Health Connect"] = true
				}
			}
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, rows.Err()
		}
		timestamps := map[string]time.Time{}
		filters := []string{"usage", "browser"}
		if allowHealth {
			filters = append(filters, "measurement", "sleep", "activity")
		}
		// Bounded source samples only. This is the latest stored reading, not a
		// claim that an operating system permission is still authorized.
		for _, kind := range filters {
			result, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind=$3 ORDER BY i.changed DESC LIMIT 24", a.App, a.ID, kind)
			if err != nil {
				return nil, err
			}
			for result.Next() {
				x, e := a.ReadItem(result)
				if e != nil {
					result.Close()
					return nil, e
				}
				var rec struct{ Source string }
				if json.Unmarshal(x.Data, &rec) == nil && x.Changed.After(timestamps[rec.Source]) {
					timestamps[rec.Source] = x.Changed
				}
			}
			result.Close()
			if result.Err() != nil {
				return nil, result.Err()
			}
		}
		for _, src := range []struct{ input, app, title, help string }{
			{"Chrome", "daily", "Chrome extension", "Sign in from the extension and allow activity access."},
			{"Windows", "daily", "Windows activity", "Open Daily on Windows and enable app usage."},
			{"Android", "daily", "Android activity", "Allow usage access in Daily on Android."},
			{"Health Connect", "health", "Health Connect", "Review read permissions and connected apps on Android."},
		} {
			if src.app == "health" && !allowHealth {
				continue
			}
			t := timestamps[src.input]
			status := "No recent records"
			if !t.IsZero() {
				status = "Recent records"
				if time.Since(t) > 48*time.Hour {
					status = "Sync delayed"
				}
			}
			if active[src.input] {
				if a.Protected || health.Protected {
					status = "Background import paused by PIN"
				} else if t.IsZero() {
					status = "Authorized · waiting for data"
				} else if time.Since(t) <= 48*time.Hour {
					status = "Syncing"
				}
			}
			add(src.app, src.title, status, src.help, "sources", t)
		}
		last := time.Time{}
		total, failed := 0, 0
		after := ""
		for {
			entries, more, e := a.Items([]string{"subscription"}, after)
			if e != nil {
				return nil, e
			}
			for _, item := range entries {
				if !item.Owned {
					continue
				}
				total++
				var c struct {
					Checked int64
					Failed  bool
				}
				if json.Unmarshal(item.Data, &c) != nil || c.Failed {
					failed++
					continue
				}
				if c.Checked > last.UnixMilli() {
					last = time.UnixMilli(c.Checked)
				}
			}
			if more == "" {
				break
			}
			after = more
		}
		status, help := "Not connected", "Add a private HTTPS subscription in Daily."
		if total > 0 {
			status = "Subscribed"
			help = "Daily checks your subscriptions automatically."
		}
		if failed > 0 {
			status = "Refresh failed"
			help = "Check your private calendar link and replace expired links."
		}
		add("daily", "Private calendars", status, help, "calendars", last)
		var route bool
		if err = a.Tx.QueryRowContext(a.Ctx, `SELECT EXISTS(SELECT FROM lifeos_route_writer w JOIN sessions s ON w.session_key=s.digest WHERE s.member=$1 AND s.expires>now())`, a.ID).Scan(&route); err != nil {
			return nil, err
		}
		status = "No active uploader"
		if route {
			status = "Upload authorized"
		}
		add("daily", "Location history", status, "Review tracking and background location permissions on Android.", "places", time.Time{})
	case "markets":
		var paused bool
		var last sql.NullTime
		if e := a.Tx.QueryRowContext(a.Ctx, "SELECT paused,refreshed FROM market_service WHERE singleton").Scan(&paused, &last); e != nil && e != sql.ErrNoRows {
			return nil, e
		}
		status, help := "Not configured", "The server needs a provider key and archival permission for expanded coverage."
		if marketsmodel.WorldEnabled() {
			status, help = "Configured", "Last update refers to the instrument directory, not live quotes."
			if paused {
				status, help = "Paused", "Review the provider status in Markets."
			}
		}
		add("markets", "Twelve Data", status, help, "provider", last.Time)
	}
	return out, nil
}
