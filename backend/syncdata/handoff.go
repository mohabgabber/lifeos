package syncdata

import (
	"encoding/json"
	homeservice "lifeos/backend/home/service"
	"lifeos/backend/internal/platform"
	shieldpkg "lifeos/backend/shield"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"slices"
	"time"
)

// Pointers never mutate the underlying item. Each session has its own latest
// pointer and losing that session withdraws all its offers.
func Handoff(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Op, Device, App, ID string
		State               json.RawMessage
		Widgets             []string
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	user, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	key := platform.SessionDigest(r)
	allowed := func(app string) bool {
		if !slices.Contains(syncdatamodel.ContinuationApps, app) {
			return false
		}
		if app == "finance" {
			lock, e := platform.FinanceLock(ctx, tx, user.ID, key)
			u, ae := platform.Who(ctx, tx, r)
			return e == nil && ae == nil && !lock.Enabled && !u.Restricted
		}
		gate, e := s.AppPolicy(ctx, tx, platform.AppSession{Member: user, Session: key, App: app})
		return e == nil && !gate.Protected && !gate.Restricted && gate.Check() == nil
	}
	switch in.Op {
	case "brief":
		base := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: user, Session: key, App: "settings"}}
		result, err := homeservice.HomeBrief(s, base, r, in.State)
		if err != nil {
			return nil, err
		}
		return result, tx.Commit()
	case "activity":
		// Never include protected previews, even for a previously unlocked device.
		activities := []platform.Fields{}
		if g, e := s.AppPolicy(ctx, tx, platform.AppSession{Member: user, Session: key, App: "shield"}); e == nil && !g.Protected && !g.Restricted && g.Check() == nil {
			report := shieldpkg.ShieldReport()
			if report.Ready(time.Now()) {
				rows, e := tx.QueryContext(ctx, "SELECT id FROM shield_peer WHERE owner=$1 AND NOT mesh_only", user.ID)
				if e != nil {
					return nil, e
				}
				n := 0
				for rows.Next() {
					var id string
					if e = rows.Scan(&id); e != nil {
						rows.Close()
						return nil, e
					}
					if t, ok := report.Traffic[id]; ok && t.Handshake > time.Now().Unix()-180 {
						n++
					}
				}
				rows.Close()
				if e = rows.Err(); e != nil {
					return nil, e
				}
				if n > 0 {
					activities = append(activities, platform.Fields{"app": "shield", "title": "VPN · recently connected", "count": n})
				}
			}
		}
		for _, app := range []string{"learning"} {
			if !allowed(app) {
				continue
			}
			var data []byte
			if err := tx.QueryRowContext(ctx, "SELECT payload FROM lifeos_handoff WHERE app=$1 AND session_key=$2 AND changed>now()-interval '2 hours'", app, key).Scan(&data); err != nil {
				continue
			}
			raw, e := platform.AppSeal("settings", user.ID, "continue/"+app+"/"+key, data, false)
			var p platform.Fields
			if e == nil && json.Unmarshal(raw, &p) == nil && p != nil {
				p["app"] = app
				p["title"] = "Resume study"
				activities = append(activities, p)
			}
		}
		return platform.Fields{"items": activities}, nil
	case "finish":
		if !slices.Contains([]string{"finance", "toolbox"}, in.App) || in.ID == "" || !allowed(in.App) {
			return nil, platform.Forbidden
		}
		rows, e := tx.QueryContext(ctx, "SELECT session_key,payload FROM lifeos_handoff WHERE app=$1 AND session_key IN (SELECT digest FROM sessions WHERE member=$2) FOR UPDATE", in.App, user.ID)
		if e != nil {
			return nil, e
		}
		var keys []string
		for rows.Next() {
			var source string
			var raw []byte
			if e = rows.Scan(&source, &raw); e != nil {
				rows.Close()
				return nil, e
			}
			plain, de := platform.AppSeal("settings", user.ID, "continue/"+in.App+"/"+source, raw, false)
			var saved struct{ ID string }
			if de == nil && json.Unmarshal(plain, &saved) == nil && saved.ID == in.ID {
				keys = append(keys, source)
			}
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, rows.Err()
		}
		if len(keys) > 0 {
			if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_handoff WHERE app=$1 AND session_key=ANY($2)", in.App, keys); e != nil {
				return nil, e
			}
		}
		return platform.Done, tx.Commit()
	case "save":
		if !allowed(in.App) {
			return platform.Done, nil
		}
		if in.ID == "" || len(in.ID) > 240 || len(in.State) > 32768 || !slices.Contains([]string{"Web", "Android", "Windows"}, in.Device) {
			return nil, platform.Bad("Invalid continuation")
		}
		var state platform.Fields
		if json.Unmarshal(in.State, &state) != nil || state == nil {
			return nil, platform.Bad("Invalid position")
		}
		raw, err := json.Marshal(platform.Fields{"id": in.ID, "data": state})
		if err != nil {
			return nil, err
		}
		sealed, err := platform.AppSeal("settings", user.ID, "continue/"+in.App+"/"+key, raw, true)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_handoff(session_key,app,device,payload) VALUES($1,$2,$3,$4)
  ON CONFLICT(session_key,app) DO UPDATE SET changed=clock_timestamp(),payload=$4,device=$3`, key, in.App, in.Device, sealed)
		if err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	case "layout":
		if in.Widgets == nil {
			return nil, platform.Bad("Select widgets")
		}
		for i, v := range in.Widgets {
			if !slices.Contains(syncdatamodel.HomeWidgets, v) || slices.Contains(in.Widgets[:i], v) {
				return nil, platform.Bad("Invalid widget")
			}
		}
		raw, _ := json.Marshal(in.Widgets)
		_, err = tx.ExecContext(ctx, "INSERT INTO lifeos_dashboard(member,widgets) VALUES($1,$2) ON CONFLICT(member) DO UPDATE SET widgets=$2", user.ID, string(raw))
		if err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	case "list":
	default:
		return nil, platform.Bad("Choose a dashboard action")
	}
	var widgets []string
	var raw []byte
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT widgets FROM lifeos_dashboard WHERE member=$1),'["moments","context","continue","focus","schedule","workout"]'::jsonb)`, user.ID).Scan(&raw); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &widgets); err != nil {
		return nil, err
	}
	if in.Widgets != nil {
		for i, v := range in.Widgets {
			if !slices.Contains(syncdatamodel.HomeWidgets, v) || slices.Contains(in.Widgets[:i], v) {
				return nil, platform.Bad("Invalid widget")
			}
		}
		widgets = in.Widgets
	}
	items := []platform.Fields{}
	if slices.Contains(widgets, "continue") {
		rows, err := tx.QueryContext(ctx, `SELECT app,device,session_key,payload,changed FROM
 (SELECT DISTINCT ON(app) app,device,session_key,payload,changed FROM lifeos_handoff h JOIN sessions s ON s.digest=h.session_key
 WHERE s.member=$1 AND s.expires>now() AND changed>now()-interval '7 days' ORDER BY app,changed DESC) q
 WHERE session_key<>$2 ORDER BY changed DESC`, user.ID, key)
		if err != nil {
			return nil, err
		}
		type record struct {
			app, device, source string
			payload             []byte
			changed             time.Time
		}
		var all []record
		for rows.Next() {
			var p record
			if err = rows.Scan(&p.app, &p.device, &p.source, &p.payload, &p.changed); err != nil {
				rows.Close()
				return nil, err
			}
			all = append(all, p)
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, rows.Err()
		}
		for _, p := range all {
			if !allowed(p.app) {
				continue
			}
			plain, e := platform.AppSeal("settings", user.ID, "continue/"+p.app+"/"+p.source, p.payload, false)
			var item platform.Fields
			if e != nil || json.Unmarshal(plain, &item) != nil {
				continue
			}
			item["app"] = p.app
			item["device"] = p.device
			item["changed"] = p.changed.UnixMilli()
			items = append(items, item)
		}
	}
	out := platform.Fields{"widgets": widgets, "items": items}
	// Offer navigation only. Opening the diary still requires the Daily gate.
	if slices.Contains(widgets, "moments") {
		gate, e := s.AppPolicy(ctx, tx, platform.AppSession{Member: user, Session: key, App: "daily"})
		out["momentsAvailable"] = e == nil && !gate.Restricted && gate.Check() == nil
	}
	if slices.Contains(widgets, "context") {
		base := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: user, Session: key, App: "daily"}}
		out["context"], out["lights"] = homeservice.DayDesk(s, base, r, allowed("finance"))
	}
	return out, nil
}
