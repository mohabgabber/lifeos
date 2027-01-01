package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"slices"
	"time"
)

// Explicit allowlist. Never transfer profile data, offline storage, credentials
// or device-only settings through a layout snapshot.
func SnapshotPreferences(raw Preferences) platform.Fields {
	p := raw.CurrentApps()
	if p.Motion == "" {
		p.Motion = "system"
	}
	if p.Density == "" {
		p.Density = "standard"
	}
	return platform.Fields{"timeZone": p.TimeZone, "region": p.Region, "density": p.Density, "motion": p.Motion,
		"theme": p.Theme, "appThemes": p.AppThemes, "appAccents": p.AppAccents, "experience": p.Experience, "staticIcons": p.StaticIcons, "accent": p.Accent, "sounds": p.Sounds, "haptics": p.Haptics, "fontScale": p.FontScale, "dateFormat": p.DateFormat, "numberFormat": p.NumberFormat,
		"quietFrom": p.QuietFrom, "quietTo": p.QuietTo, "notifications": p.Notifications,
		"favorites": p.Favorites, "appOrder": p.AppOrder, "defaultApp": p.DefaultApp}
}

func PreferenceSnapshots(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	var cmd struct {
		Op string `json:"op"`
		ID string `json:"id"`
	}
	if err := platform.Decode(r, &cmd); err != nil {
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
	if cmd.Op != "list" {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,702))", user.ID); err != nil {
			return nil, err
		}
	}
	switch cmd.Op {
	case "list":
	case "create":
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM lifeos_preference_snapshot WHERE member=$1", user.ID).Scan(&count); err != nil {
			return nil, err
		}
		if count >= 30 {
			return nil, platform.Bad("Remove an older snapshot to make room for a new one.")
		}
		current := Defaults(s)
		var raw []byte
		err = tx.QueryRowContext(ctx, "SELECT body FROM lifeos_preferences WHERE member=$1", user.ID).Scan(&raw)
		if err == nil {
			if err = json.Unmarshal(raw, &current); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if !current.Launcher && current.DefaultApp == "finance" {
			current.DefaultApp = "home"
		}
		id := platform.RandomID()
		selected := SnapshotPreferences(current)
		extra, e := portable(s, ctx, tx, platform.AppSession{Member: user, Session: platform.SessionDigest(r)}, nil)
		if e != nil {
			return nil, e
		}
		selected["portable"] = extra
		payload, err := json.Marshal(selected)
		if err != nil {
			return nil, err
		}
		encrypted, err := platform.AppSeal("settings", user.ID, "layout/"+id, payload, true)
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO lifeos_preference_snapshot(member,id,payload) VALUES ($1,$2,$3)", user.ID, id, encrypted); err != nil {
			return nil, err
		}
	case "remove":
		if cmd.ID == "" || len(cmd.ID) > 160 {
			return nil, platform.Bad("Select a snapshot")
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_preference_snapshot WHERE member=$1 AND id=$2", user.ID, cmd.ID); err != nil {
			return nil, err
		}
	default:
		return nil, platform.Bad("Choose an action")
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,created,payload FROM lifeos_preference_snapshot WHERE member=$1 ORDER BY created DESC", user.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []platform.Fields{}
	for rows.Next() {
		var id string
		var at time.Time
		var payload []byte
		if err = rows.Scan(&id, &at, &payload); err != nil {
			return nil, err
		}
		raw, err := platform.AppSeal("settings", user.ID, "layout/"+id, payload, false)
		if err != nil {
			return nil, err
		}
		var prefs Preferences
		if err = json.Unmarshal(raw, &prefs); err != nil {
			return nil, err
		}
		out = append(out, platform.Fields{"id": id, "created": at, "layout": SnapshotPreferences(prefs)})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return platform.Fields{"items": out}, tx.Commit()
}

func RestorePortable(s *platform.Server, ctx context.Context, tx *sql.Tx, a platform.AppSession, id string) error {
	if len(id) > 160 {
		return platform.Bad("Select a backup")
	}
	var encrypted []byte
	if err := tx.QueryRowContext(ctx, "SELECT payload FROM lifeos_preference_snapshot WHERE member=$1 AND id=$2", a.ID, id).Scan(&encrypted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return platform.Missing
		}
		return err
	}
	raw, err := platform.AppSeal("settings", a.ID, "layout/"+id, encrypted, false)
	if err != nil {
		return err
	}
	var data struct{ Portable *profilemodel.PortableLayout }
	if err = json.Unmarshal(raw, &data); err != nil || data.Portable == nil {
		return err
	}
	_, err = portable(s, ctx, tx, a, data.Portable)
	return err
}

// Only copy selected layout fields. Device locks, app grants, account data,
// location choices, calendar links and active sessions stay untouched.
func portable(s *platform.Server, ctx context.Context, tx *sql.Tx, a platform.AppSession, restore *profilemodel.PortableLayout) (*profilemodel.PortableLayout, error) {
	p := &profilemodel.PortableLayout{Rules: []profilemodel.PortableAlert{}}
	if restore == nil {
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT widgets FROM lifeos_dashboard WHERE member=$1),'["continue","focus","workout"]'::jsonb)`, a.ID).Scan(&raw); e != nil {
			return nil, e
		}
		if e := json.Unmarshal(raw, &p.Widgets); e != nil {
			return nil, e
		}
		rows, e := tx.QueryContext(ctx, "SELECT app,event,channels FROM lifeos_delivery WHERE member=$1", a.ID)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		for rows.Next() {
			var r profilemodel.PortableAlert
			if e = rows.Scan(&r.App, &r.Event, &raw); e != nil {
				return nil, e
			}
			if e = json.Unmarshal(raw, &r.Channels); e != nil {
				return nil, e
			}
			p.Rules = append(p.Rules, r)
		}
		if e = rows.Err(); e != nil {
			return nil, e
		}
	} else {
		if restore.Widgets != nil {
			widgets := slices.DeleteFunc(restore.Widgets, func(k string) bool { return !slices.Contains(syncdatamodel.HomeWidgets, k) })
			raw, _ := json.Marshal(widgets)
			if _, e := tx.ExecContext(ctx, "INSERT INTO lifeos_dashboard(member,widgets) VALUES($1,$2) ON CONFLICT(member) DO UPDATE SET widgets=$2", a.ID, string(raw)); e != nil {
				return nil, e
			}
		}
		if restore.Rules != nil {
			if _, e := tx.ExecContext(ctx, "DELETE FROM lifeos_delivery WHERE member=$1", a.ID); e != nil {
				return nil, e
			}
			for _, r := range restore.Rules {
				app := profilemodel.AppFamily(r.App)
				if !slices.Contains(profilemodel.LauncherApps, app) {
					continue
				}
				raw, _ := json.Marshal(r.Channels)
				if _, e := tx.ExecContext(ctx, "INSERT INTO lifeos_delivery(member,app,event,channels) VALUES($1,$2,$3,$4) ON CONFLICT(member,app,event) DO UPDATE SET channels=excluded.channels", a.ID, app, r.Event, string(raw)); e != nil {
					return nil, e
				}
			}
		}
	}
	for _, app := range []string{"daily", "mind"} {
		a.App = app
		gate, e := s.AppPolicy(ctx, tx, a)
		if e != nil {
			return nil, e
		}
		if gate.Protected || gate.Restricted || gate.Check() != nil {
			break
		}
		x := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
		if app == "mind" {
			if restore != nil && restore.Intervals == nil {
				continue
			}
			item, e := x.Personal("timer", "focus")
			if e != nil {
				return nil, e
			}
			t := dailymodel.DefaultFocus()
			if item.Version > 0 {
				if e = json.Unmarshal(item.Data, &t); e != nil {
					return nil, e
				}
			}
			if restore == nil {
				plan := t.Plan
				plan.Label = ""
				p.Intervals = &plan
			} else if !t.Active() && restore.Intervals.Valid() {
				old := t.Plan.Label
				t.Plan = *restore.Intervals
				t.Plan.Label = old
				if _, e = x.Save(item, t); e != nil {
					return nil, e
				}
			}
			continue
		}
		proof, e := platform.AppProof("daily", a.ID, "source/preferences", "daily.preferences")
		if e != nil {
			return nil, e
		}
		item, e := x.Get(platform.Digest(proof), true)
		if errors.Is(e, sql.ErrNoRows) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if !item.Owned || item.Kind != "preferences" {
			continue
		}
		var d dailyrecords.DailyRecord
		if e = json.Unmarshal(item.Data, &d); e != nil {
			return nil, e
		}
		if d.Options == nil {
			d.Options = map[string]string{}
		}
		p.Daily = map[string]string{}
		for _, key := range []string{"layout", "theme", "density", "weekStart", "clock", "startHour", "endHour"} {
			if v, ok := d.Options[key]; ok {
				p.Daily[key] = v
			}
			if restore != nil && restore.Daily != nil {
				if value, ok := restore.Daily[key]; ok {
					d.Options[key] = value
				} else {
					delete(d.Options, key)
				}
			}
		}
		if restore != nil && restore.Daily != nil {
			if e = d.Validate(); e != nil {
				return nil, e
			}
			if _, e = x.Save(item, d); e != nil {
				return nil, e
			}
		}
	}
	return p, nil
}
