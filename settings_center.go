package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

const centerSchema = `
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

type notificationRule struct {
	Web      bool   `json:"web"`
	Android  bool   `json:"android"`
	Windows  bool   `json:"windows"`
	Priority string `json:"priority"`
	Group    bool   `json:"group"`
}

func appFamily(id string) string {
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
func clientChannel(r *http.Request) string {
	switch r.Header.Get("X-LifeOS-Client") {
	case "Windows", "Android", "Web":
		return r.Header.Get("X-LifeOS-Client")
	}
	if nativeClient(r) {
		return "Android"
	}
	return "Web"
}

func (s *server) centerSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Op, ID, Name, App, Event string
		Rule                     notificationRule
	}
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	ctx := r.Context()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	me, e := sessionMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	switch in.Op {
	case "rename":
		name := strings.TrimSpace(in.Name)
		if len([]rune(name)) > 64 || strings.ContainsAny(name, "\r\n\t") {
			return nil, bad("Choose a short device name")
		}
		rows, e := tx.QueryContext(ctx, "SELECT digest FROM sessions WHERE member=$1 AND expires>now()", me.ID)
		if e != nil {
			return nil, e
		}
		var selected string
		for rows.Next() {
			var k string
			if e = rows.Scan(&k); e != nil {
				rows.Close()
				return nil, e
			}
			if deviceID(k) == in.ID {
				selected = k
			}
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
		if selected == "" {
			return nil, missing
		}
		if _, e = tx.ExecContext(ctx, "UPDATE lifeos_device SET nickname=$1 WHERE session_key=$2", name, selected); e != nil {
			return nil, e
		}
		return done, tx.Commit()
	case "test":
		if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_notice(member,app,event,subject) VALUES($1,'settings','notification-test','test') ON CONFLICT(member,app,event,subject) DO UPDATE SET created=now(),seen=false,dismissed=false", me.ID); e != nil {
			return nil, e
		}
		return done, tx.Commit()
	case "app-notifications", "delivery":
		if !slices.Contains(launcherApps, in.App) || appFamily(in.App) != in.App || len(in.Event) > 60 || !slices.Contains([]string{"normal", "high", "quiet"}, in.Rule.Priority) {
			return nil, bad("Check alert settings")
		}
		if in.Op == "app-notifications" {
			if in.Event != "" {
				return nil, bad("Select a whole app")
			}
			if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_delivery WHERE member=$1 AND app=$2", me.ID, in.App); e != nil {
				return nil, e
			}
		}
		if in.Event != "" {
			var seen bool
			if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM lifeos_notice WHERE member=$1 AND event=$2)", me.ID, in.Event).Scan(&seen); e != nil {
				return nil, e
			}
			if !seen {
				return nil, bad("Choose an existing notification type")
			}
		}
		b, _ := json.Marshal(in.Rule)
		if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_delivery(member,app,event,channels) VALUES($1,$2,$3,$4) ON CONFLICT(member,app,event) DO UPDATE SET channels=excluded.channels", me.ID, in.App, in.Event, string(b)); e != nil {
			return nil, e
		}
		return done, tx.Commit()
	case "list", "notifications":
	default:
		return nil, bad("Choose a settings action")
	}
	var services, files []fields
	rules := map[string]json.RawMessage{}
	events := map[string][]string{}
	rows, e := tx.QueryContext(ctx, "SELECT app,event,channels FROM lifeos_delivery WHERE member=$1", me.ID)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var app, event string
		var b []byte
		if e = rows.Scan(&app, &event, &b); e != nil {
			rows.Close()
			return nil, e
		}
		rules[app+"/"+event] = b
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	if in.Op == "notifications" {
		return fields{"rules": rules}, nil
	}
	rows, e = tx.QueryContext(ctx, "SELECT DISTINCT app,event FROM lifeos_notice WHERE member=$1 AND created>now()-interval '90 days' AND event<>'activity' ORDER BY app,event", me.ID)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var app, event string
		if e = rows.Scan(&app, &event); e != nil {
			rows.Close()
			return nil, e
		}
		f := appFamily(app)
		if !slices.Contains(events[f], event) {
			events[f] = append(events[f], event)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	storage := map[string]fields{}
	for _, app := range []string{"research", "learning", "diary", "careers", "toolbox", "health", "daily", "mind", "music", "hobbies", "projects", "forecasts", "markets", "shield"} {
		gate, e := s.appPolicy(ctx, tx, appSession{member: me, Session: sessionDigest(r), App: app})
		if e != nil {
			return nil, e
		}
		if gate.check() != nil {
			continue
		}
		a := appRequest{ctx, tx, gate}
		size, e := a.usage()
		if e != nil {
			return nil, e
		}
		if size > 0 || academyStorage(app) || slices.Contains(storageApps, app) {
			storage[app] = fields{"used": size, "quota": int64(a.Quota) << 20}
		}
		if size > 0 {
			rows, e = tx.QueryContext(ctx, `WITH f AS (SELECT item,slot,total,checksum,received,created,row_number() OVER (PARTITION BY checksum ORDER BY created) AS dup FROM lifeos_file WHERE app=$1 AND owner=$2)
 SELECT item,slot,total,received,checksum<>'' AND dup>1,created FROM f ORDER BY total DESC LIMIT 10`, app, me.ID)
			if e != nil {
				return nil, e
			}
			for rows.Next() {
				var id, slot string
				var total, received int64
				var dup bool
				var created time.Time
				if e = rows.Scan(&id, &slot, &total, &received, &dup, &created); e != nil {
					rows.Close()
					return nil, e
				}
				files = append(files, fields{"app": app, "slot": slot, "item": id, "size": total, "received": received, "duplicate": dup, "created": created})
			}
			rows.Close()
			if rows.Err() != nil {
				return nil, rows.Err()
			}
		}
		linked, err := s.integrationStatus(a)
		if err != nil {
			return nil, err
		}
		services = append(services, linked...)
	}
	c, e := cinemaMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if !c.hidden() && c.authorize(ctx, tx, "") == nil {
		var n int64
		if e = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1 AND NOT concealed", me.ID).Scan(&n); e != nil {
			return nil, e
		}
		storage["cinema"] = fields{"used": n, "quota": int64(c.quota) << 20}
	}
	if u, err := who(ctx, tx, r); err == nil && !u.Restricted {
		n, q, e := memberStorage(ctx, tx, u.ID)
		if e != nil {
			return nil, e
		}
		storage["finance"] = fields{"used": n, "quota": int64(q) << 20}
	}
	for app, x := range storage {
		if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_usage_point(member,app,used) VALUES($1,$2,$3) ON CONFLICT(member,app,day) DO UPDATE SET used=excluded.used WHERE lifeos_usage_point.used<>excluded.used", me.ID, app, x["used"]); e != nil {
			return nil, e
		}
		var delta int64
		if e = tx.QueryRowContext(ctx, "SELECT $3::bigint-coalesce((SELECT used FROM lifeos_usage_point WHERE member=$1 AND app=$2 AND day>=current_date-30 ORDER BY day LIMIT 1),$3::bigint)", me.ID, app, x["used"]).Scan(&delta); e != nil {
			return nil, e
		}
		x["change"] = delta
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_usage_point WHERE member=$1 AND day<current_date-90", me.ID); e != nil {
		return nil, e
	}
	devices, err := syncDevices(ctx, tx, me.ID, sessionDigest(r))
	if err != nil {
		return nil, err
	}
	return fields{"devices": devices, "checked": time.Now().UTC(), "storage": storage, "files": files, "services": services, "rules": rules, "events": events}, tx.Commit()
}

// Only return operational metadata for this member. Do not expose subscription
// URLs, source names, imported activity, Google grants or provider usernames.
func (s *server) integrationStatus(a appRequest) ([]fields, error) {
	out := []fields{}
	add := func(app, label, status, detail, action string, at time.Time) {
		row := fields{"app": app, "label": label, "status": status, "detail": detail, "action": action}
		if !at.IsZero() {
			row["last"] = at
		}
		out = append(out, row)
	}
	switch a.App {
	case "daily":
		health, err := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: "health"})
		if err != nil {
			return nil, err
		}
		allowHealth := health.check() == nil
		active := map[string]bool{}
		rows, err := a.tx.QueryContext(a.ctx, `SELECT d.selection,d.proof,coalesce(l.client,'') FROM lifeos_daily_device d JOIN sessions s ON s.digest=d.session_key LEFT JOIN lifeos_device l ON l.session_key=s.digest WHERE s.member=$1 AND s.expires>now()`, a.ID)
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
			clear, e := appSeal("daily", a.ID, "device/"+proof, raw, false)
			var selection dailyEnrollment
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
			result, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind=$3 ORDER BY i.changed DESC LIMIT 24", a.App, a.ID, kind)
			if err != nil {
				return nil, err
			}
			for result.Next() {
				x, e := a.readItem(result)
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
			entries, more, e := a.items([]string{"subscription"}, after)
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
		if err = a.tx.QueryRowContext(a.ctx, `SELECT EXISTS(SELECT FROM lifeos_route_writer w JOIN sessions s ON w.session_key=s.digest WHERE s.member=$1 AND s.expires>now())`, a.ID).Scan(&route); err != nil {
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
		if e := a.tx.QueryRowContext(a.ctx, "SELECT paused,refreshed FROM market_service WHERE singleton").Scan(&paused, &last); e != nil && e != sql.ErrNoRows {
			return nil, e
		}
		status, help := "Not configured", "The server needs a provider key and archival permission for expanded coverage."
		if worldEnabled() {
			status, help = "Configured", "Last update refers to the instrument directory, not live quotes."
			if paused {
				status, help = "Paused", "Review the provider status in Markets."
			}
		}
		add("markets", "Twelve Data", status, help, "provider", last.Time)
	}
	return out, nil
}
