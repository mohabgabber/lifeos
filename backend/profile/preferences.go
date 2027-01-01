package profile

import (
	"database/sql"
	"encoding/json"
	"errors"
	homemodel "lifeos/backend/home/model"
	homeservice "lifeos/backend/home/service"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	profileservice "lifeos/backend/profile/service"
	"net/http"
	"slices"
	"time"
)

func Preferences(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	p := profileservice.Defaults(s)
	w.Header().Set("X-LifeOS-Profile", platform.Digest("prefs/"+me.ID))
	if r.Method != http.MethodGet {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,702))", me.ID); err != nil {
			return nil, err
		}
	}
	mask := r.Header.Get("X-LifeOS-Local")
	{
		var raw []byte
		err = tx.QueryRowContext(ctx, "SELECT body FROM lifeos_preferences WHERE member=$1", me.ID).Scan(&raw)
		if err == nil {
			if err = json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
			// Older clients stored Finance when a separate launcher did not exist.
			if !p.Launcher && p.DefaultApp == "finance" {
				p.DefaultApp = "home"
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if r.Method == http.MethodPut {
		remote := p
		p = profileservice.Defaults(s)
		if err = platform.Decode(r, &p); err != nil {
			return nil, err
		}
		p.PreserveLocal(remote, mask)
		// Older clients and stale appearance forms cannot reset a newer city choice.
		p.WeatherCity = remote.WeatherCity
		p.HomeName, p.HomeQuote = "", nil
		if id := r.Header.Get("X-LifeOS-Restore"); id != "" {
			if err = profileservice.RestorePortable(s, ctx, tx, platform.AppSession{Member: me, Session: platform.SessionDigest(r)}, id); err != nil {
				return nil, err
			}
		}
	}
	// Normalize saved preferences from previous releases.
	if p.Locale == "ar" {
		p.Locale = "en"
	}
	// Old clients saved the Finance guide as a standalone app.
	p.AppOrder = slices.DeleteFunc(p.AppOrder, func(id string) bool { return id == "help" })
	p.Favorites = slices.DeleteFunc(p.Favorites, func(id string) bool { return id == "help" })
	if p.DefaultApp == "help" {
		p.DefaultApp = "home"
	}
	p.RemoveRetiredApps()
	separateHealth := r.Header.Get("X-LifeOS-Daily") == "2"
	dailyClient := r.Header.Get("X-LifeOS-Daily") == "1"
	if dailyClient {
		p = p.DailyView(true)
	}
	if r.Header.Get("X-LifeOS-Shell") == "2" {
		p = p.WorkspaceView()
	}
	if separateHealth {
		p = p.CurrentApps()
	}
	if r.URL.Path == "/api/v1/preferences/weather" {
		var choice struct {
			City *homemodel.WeatherCity `json:"city"`
		}
		if err = platform.Decode(r, &choice); err != nil {
			return nil, err
		}
		if choice.City != nil && !choice.City.Valid() {
			return nil, platform.Bad("Choose a city from the results")
		}
		p.WeatherCity = choice.City
	} else if r.Method == http.MethodPost {
		var choice struct {
			App      string `json:"app"`
			Favorite bool   `json:"favorite"`
		}
		if err = platform.Decode(r, &choice); err != nil {
			return nil, err
		}
		if !slices.Contains(profilemodel.LauncherApps, choice.App) {
			return nil, platform.Bad("Choose an available app")
		}
		if i := slices.Index(p.Favorites, choice.App); i < 0 && choice.Favorite {
			p.Favorites = append(p.Favorites, choice.App)
		} else if i >= 0 && !choice.Favorite {
			p.Favorites = slices.Delete(p.Favorites, i, i+1)
		}
	}
	if r.Method != http.MethodGet {
		p.Launcher = true
		if p.Favorites == nil {
			p.Favorites = []string{}
		}
		if p.AppOrder == nil {
			p.AppOrder = []string{}
		}
		p.RemoveRetiredApps()
		if err = p.Validate(); err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(p)
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_preferences(member,body) VALUES($1,$2)
  ON CONFLICT(member) DO UPDATE SET body=excluded.body`, me.ID, raw)
		if err != nil {
			return nil, err
		}
	}
	p.HomeName = me.Name
	p.HomeQuote = homeservice.QuoteForDay(me.ID, p, time.Now())
	if separateHealth {
		return p.CurrentApps(), tx.Commit()
	}
	return p.DailyView(dailyClient), tx.Commit()
}
