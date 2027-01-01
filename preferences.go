package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"lifeos/internal/finance"
)

type preferences struct {
	WeatherCity    *weatherCity `json:"weatherCity,omitempty"`
	HomeName       string       `json:"homeName,omitempty"`
	HomeQuote      *homeQuote   `json:"homeQuote,omitempty"`
	Experience     string       `json:"experience,omitempty"`
	StaticIcons    bool         `json:"staticIcons,omitempty"`
	Reader         string       `json:"reader,omitempty"`
	ReaderFont     string       `json:"readerFont,omitempty"`
	ReadingScale   int          `json:"readingScale,omitempty"`
	ReadingWidth   int          `json:"readingWidth,omitempty"`
	ReadingLeading int          `json:"readingLeading,omitempty"`
	ReadingGap     int          `json:"readingGap,omitempty"`
	ReadingRuler   bool         `json:"readingRuler,omitempty"`

	Locale        string            `json:"locale"`
	TimeZone      string            `json:"timeZone"`
	Region        string            `json:"region"`
	Density       string            `json:"density,omitempty"`
	Motion        string            `json:"motion,omitempty"`
	Accent        string            `json:"accent,omitempty"`
	AppAccents    map[string]string `json:"appAccents,omitempty"`
	AppThemes     map[string]string `json:"appThemes,omitempty"`
	Haptics       string            `json:"haptics,omitempty"`
	Sounds        bool              `json:"sounds,omitempty"`
	Theme         string            `json:"theme"`
	FontScale     int               `json:"fontScale"`
	DateFormat    string            `json:"dateFormat"`
	NumberFormat  string            `json:"numberFormat"`
	QuietFrom     string            `json:"quietFrom,omitempty"`
	QuietTo       string            `json:"quietTo,omitempty"`
	Notifications bool              `json:"notifications"`
	OfflineMB     int               `json:"offlineMB"`
	Bio           string            `json:"bio,omitempty"`
	Favorites     []string          `json:"favorites"`
	AppOrder      []string          `json:"appOrder"`
	DefaultApp    string            `json:"defaultApp"`
	Launcher      bool              `json:"launcher,omitempty"`
}

func insertPreferences(ctx context.Context, tx *sql.Tx, id string, p preferences) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO lifeos_preferences(member,body) VALUES($1,$2) ON CONFLICT DO NOTHING", id, raw)
	return err
}

func (s *server) defaults() preferences {
	zone := "UTC"
	if s.zone != nil {
		zone = s.zone.String()
	}
	return preferences{Locale: "en", Region: "EG", TimeZone: zone, Theme: "dark", FontScale: 100, DateFormat: "auto", NumberFormat: "auto",
		Notifications: true, Favorites: []string{}, DefaultApp: "home", AppOrder: []string{}}
}

var launcherApps = []string{"finance", "cinema", "music", "health", "mind", "daily", "hobbies", "atlas", "toolbox", "research", "learning", "diary", "careers", "shield", "mesh", "markets", "projects", "forecasts", "settings"}

var preferenceAccent = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var preferenceThemes = []string{"dark", "light", "system", "obsidian", "nordic", "graphite"}

// Device overrides deliberately never enter the cloud profile. Explicit masks
// preserve the most recent shared values, even when another client has edited them.
func (p *preferences) preserveLocal(remote preferences, mask string) {
	keys := strings.Split(mask, ",")
	if slices.Contains(keys, "device") {
		p.OfflineMB = remote.OfflineMB
	}
	if slices.Contains(keys, "appearance") {
		p.AppAccents = remote.AppAccents
		p.Experience, p.StaticIcons = remote.Experience, remote.StaticIcons
		p.Reader, p.ReaderFont, p.ReadingScale, p.ReadingWidth, p.ReadingLeading, p.ReadingGap, p.ReadingRuler = remote.Reader, remote.ReaderFont, remote.ReadingScale, remote.ReadingWidth, remote.ReadingLeading, remote.ReadingGap, remote.ReadingRuler
		p.Theme, p.Accent, p.AppThemes, p.FontScale, p.Motion, p.Density, p.Sounds, p.Haptics = remote.Theme, remote.Accent, remote.AppThemes, remote.FontScale, remote.Motion, remote.Density, remote.Sounds, remote.Haptics
	}
	if slices.Contains(keys, "alerts") {
		p.Notifications, p.QuietFrom, p.QuietTo = remote.Notifications, remote.QuietFrom, remote.QuietTo
	}
}
func (p preferences) validate() error {
	if !slices.Contains([]string{"", "minimal", "balanced", "immersive"}, p.Experience) || !slices.Contains([]string{"", "auto", "dark", "paper", "sepia", "oled"}, p.Reader) || !slices.Contains([]string{"", "system", "serif", "sans", "mono"}, p.ReaderFont) || p.ReadingWidth != 0 && (p.ReadingWidth < 400 || p.ReadingWidth > 1200) || p.ReadingScale != 0 && (p.ReadingScale < 80 || p.ReadingScale > 200) || p.ReadingLeading != 0 && (p.ReadingLeading < 110 || p.ReadingLeading > 240) || p.ReadingGap < 0 || p.ReadingGap > 60 {
		return bad("Choose supported reading and experience settings")
	}
	if p.Accent != "" && !preferenceAccent.MatchString(p.Accent) || !slices.Contains([]string{"", "off", "light", "medium", "strong"}, p.Haptics) {
		return bad("Check accent and feedback")
	}
	for app, accent := range p.AppAccents {
		if !slices.Contains(launcherApps, app) || !preferenceAccent.MatchString(accent) {
			return bad("Check app accent")
		}
	}
	for app, theme := range p.AppThemes {
		if !slices.Contains(launcherApps, app) || !slices.Contains(preferenceThemes, theme) {
			return bad("Check app theme")
		}
	}
	if p.Locale != "en" || !finance.ValidLabel(p.Region, 50) || !finance.ValidLabel(p.Bio, 400) {
		return bad("Choose English, a region and a one-line biography up to 400 characters")
	}
	if !finance.ValidLabel(p.TimeZone, 80) || (!strings.Contains(p.TimeZone, "/") && p.TimeZone != "UTC") {
		return bad("Choose an IANA time zone")
	}
	if _, err := time.LoadLocation(p.TimeZone); err != nil {
		return bad("Choose a known time zone")
	}
	if !slices.Contains([]string{"auto", "dmy", "mdy", "iso"}, p.DateFormat) || !slices.Contains([]string{"auto", "latin", "arabic"}, p.NumberFormat) ||
		!slices.Contains([]string{"", "standard", "compact", "comfortable", "spacious"}, p.Density) ||
		!slices.Contains([]string{"", "system", "reduced", "subtle", "expressive"}, p.Motion) ||
		!slices.Contains([]string{"dark", "light", "system", "obsidian", "nordic", "graphite"}, p.Theme) || p.FontScale < 85 || p.FontScale > 160 || p.OfflineMB < 0 || p.OfflineMB > 4096 {
		return bad("Check display preferences and storage limit")
	}
	if p.QuietFrom != "" || p.QuietTo != "" {
		for _, hm := range []string{p.QuietFrom, p.QuietTo} {
			if _, err := time.Parse("15:04", hm); err != nil || len(hm) != 5 {
				return bad("Use HH:mm for both quiet hours")
			}
		}
	}
	if p.DefaultApp != "home" && !slices.Contains(launcherApps, p.DefaultApp) {
		return bad("Choose a start screen")
	}
	for _, group := range [][]string{p.Favorites, p.AppOrder} {
		seen := map[string]bool{}
		for _, id := range group {
			if seen[id] || !slices.Contains(launcherApps, id) {
				return bad("Choose available apps only once")
			}
			seen[id] = true
		}
	}
	return nil
}

func (s *server) preferences(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := sessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	p := s.defaults()
	w.Header().Set("X-LifeOS-Profile", digest("prefs/"+me.ID))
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
		p = s.defaults()
		if err = decode(r, &p); err != nil {
			return nil, err
		}
		p.preserveLocal(remote, mask)
		// Older clients and stale appearance forms cannot reset a newer city choice.
		p.WeatherCity = remote.WeatherCity
		p.HomeName, p.HomeQuote = "", nil
		if id := r.Header.Get("X-LifeOS-Restore"); id != "" {
			if err = s.restorePortable(ctx, tx, appSession{member: me, Session: sessionDigest(r)}, id); err != nil {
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
	p.removeRetiredApps()
	separateHealth := r.Header.Get("X-LifeOS-Daily") == "2"
	dailyClient := r.Header.Get("X-LifeOS-Daily") == "1"
	if dailyClient {
		p = p.dailyView(true)
	}
	if r.Header.Get("X-LifeOS-Shell") == "2" {
		p = p.workspaceView()
	}
	if separateHealth {
		p = p.currentApps()
	}
	if r.URL.Path == "/api/v1/preferences/weather" {
		var choice struct {
			City *weatherCity `json:"city"`
		}
		if err = decode(r, &choice); err != nil {
			return nil, err
		}
		if choice.City != nil && !choice.City.valid() {
			return nil, bad("Choose a city from the results")
		}
		p.WeatherCity = choice.City
	} else if r.Method == http.MethodPost {
		var choice struct {
			App      string `json:"app"`
			Favorite bool   `json:"favorite"`
		}
		if err = decode(r, &choice); err != nil {
			return nil, err
		}
		if !slices.Contains(launcherApps, choice.App) {
			return nil, bad("Choose an available app")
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
		p.removeRetiredApps()
		if err = p.validate(); err != nil {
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
	p.HomeQuote = quoteForDay(me.ID, p, time.Now())
	if separateHealth {
		return p.currentApps(), tx.Commit()
	}
	return p.dailyView(dailyClient), tx.Commit()
}
