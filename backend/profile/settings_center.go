package profile

import (
	"encoding/json"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/household"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	"lifeos/backend/serverinfo"
	"net/http"
	"slices"
	"strings"
	"time"
)

func CenterSettings(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Op, ID, Name, App, Event string
		Rule                     profilemodel.NotificationRule
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	ctx := r.Context()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	me, e := platform.SessionMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	switch in.Op {
	case "rename":
		name := strings.TrimSpace(in.Name)
		if len([]rune(name)) > 64 || strings.ContainsAny(name, "\r\n\t") {
			return nil, platform.Bad("Choose a short device name")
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
			if platform.DeviceID(k) == in.ID {
				selected = k
			}
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
		if selected == "" {
			return nil, platform.Missing
		}
		if _, e = tx.ExecContext(ctx, "UPDATE lifeos_device SET nickname=$1 WHERE session_key=$2", name, selected); e != nil {
			return nil, e
		}
		return platform.Done, tx.Commit()
	case "test":
		if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_notice(member,app,event,subject) VALUES($1,'settings','notification-test','test') ON CONFLICT(member,app,event,subject) DO UPDATE SET created=now(),seen=false,dismissed=false", me.ID); e != nil {
			return nil, e
		}
		return platform.Done, tx.Commit()
	case "app-notifications", "delivery":
		if !slices.Contains(profilemodel.LauncherApps, in.App) || profilemodel.AppFamily(in.App) != in.App || len(in.Event) > 60 || !slices.Contains([]string{"normal", "high", "quiet"}, in.Rule.Priority) {
			return nil, platform.Bad("Check alert settings")
		}
		if in.Op == "app-notifications" {
			if in.Event != "" {
				return nil, platform.Bad("Select a whole app")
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
				return nil, platform.Bad("Choose an existing notification type")
			}
		}
		b, _ := json.Marshal(in.Rule)
		if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_delivery(member,app,event,channels) VALUES($1,$2,$3,$4) ON CONFLICT(member,app,event) DO UPDATE SET channels=excluded.channels", me.ID, in.App, in.Event, string(b)); e != nil {
			return nil, e
		}
		return platform.Done, tx.Commit()
	case "list", "notifications":
	default:
		return nil, platform.Bad("Choose a settings action")
	}
	var services, files []platform.Fields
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
		return platform.Fields{"rules": rules}, nil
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
		f := profilemodel.AppFamily(app)
		if !slices.Contains(events[f], event) {
			events[f] = append(events[f], event)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	storage := map[string]platform.Fields{}
	for _, app := range []string{"research", "learning", "diary", "careers", "toolbox", "health", "daily", "mind", "music", "hobbies", "projects", "forecasts", "markets", "shield"} {
		gate, e := s.AppPolicy(ctx, tx, platform.AppSession{Member: me, Session: platform.SessionDigest(r), App: app})
		if e != nil {
			return nil, e
		}
		if gate.Check() != nil {
			continue
		}
		a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
		size, e := a.Usage()
		if e != nil {
			return nil, e
		}
		if size > 0 || platform.AcademyStorage(app) || slices.Contains(serverinfo.StorageApps, app) {
			storage[app] = platform.Fields{"used": size, "quota": int64(a.Quota) << 20}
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
				files = append(files, platform.Fields{"app": app, "slot": slot, "item": id, "size": total, "received": received, "duplicate": dup, "created": created})
			}
			rows.Close()
			if rows.Err() != nil {
				return nil, rows.Err()
			}
		}
		linked, err := profilemodel.IntegrationStatus(s, a)
		if err != nil {
			return nil, err
		}
		services = append(services, linked...)
	}
	c, e := cinemamodel.CinemaMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if !c.Hidden() && c.Authorize(ctx, tx, "") == nil {
		var n int64
		if e = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1 AND NOT concealed", me.ID).Scan(&n); e != nil {
			return nil, e
		}
		storage["cinema"] = platform.Fields{"used": n, "quota": int64(c.Quota) << 20}
	}
	if u, err := platform.Who(ctx, tx, r); err == nil && !u.Restricted {
		n, q, e := household.MemberStorage(ctx, tx, u.ID)
		if e != nil {
			return nil, e
		}
		storage["finance"] = platform.Fields{"used": n, "quota": int64(q) << 20}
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
	devices, err := profilemodel.SyncDevices(ctx, tx, me.ID, platform.SessionDigest(r))
	if err != nil {
		return nil, err
	}
	return platform.Fields{"devices": devices, "checked": time.Now().UTC(), "storage": storage, "files": files, "services": services, "rules": rules, "events": events}, tx.Commit()
}
