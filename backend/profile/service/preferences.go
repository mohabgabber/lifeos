package service

import (
	"context"
	"database/sql"
	"encoding/json"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	"slices"
	"strings"
	"time"
)

type Preferences struct {
	WeatherCity    *homemodel.WeatherCity `json:"weatherCity,omitempty"`
	HomeName       string                 `json:"homeName,omitempty"`
	HomeQuote      *homemodel.HomeQuote   `json:"homeQuote,omitempty"`
	Experience     string                 `json:"experience,omitempty"`
	StaticIcons    bool                   `json:"staticIcons,omitempty"`
	Reader         string                 `json:"reader,omitempty"`
	ReaderFont     string                 `json:"readerFont,omitempty"`
	ReadingScale   int                    `json:"readingScale,omitempty"`
	ReadingWidth   int                    `json:"readingWidth,omitempty"`
	ReadingLeading int                    `json:"readingLeading,omitempty"`
	ReadingGap     int                    `json:"readingGap,omitempty"`
	ReadingRuler   bool                   `json:"readingRuler,omitempty"`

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

func InsertPreferences(ctx context.Context, tx *sql.Tx, id string, p Preferences) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO lifeos_preferences(member,body) VALUES($1,$2) ON CONFLICT DO NOTHING", id, raw)
	return err
}

func Defaults(s *platform.Server) Preferences {
	zone := "UTC"
	if s.Zone != nil {
		zone = s.Zone.String()
	}
	return Preferences{Locale: "en", Region: "EG", TimeZone: zone, Theme: "dark", FontScale: 100, DateFormat: "auto", NumberFormat: "auto",
		Notifications: true, Favorites: []string{}, DefaultApp: "home", AppOrder: []string{}}
}

// Device overrides deliberately never enter the cloud profile. Explicit masks
// preserve the most recent shared values, even when another client has edited them.
func (p *Preferences) PreserveLocal(remote Preferences, mask string) {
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

func (p Preferences) Validate() error {
	if !slices.Contains([]string{"", "minimal", "balanced", "immersive"}, p.Experience) || !slices.Contains([]string{"", "auto", "dark", "paper", "sepia", "oled"}, p.Reader) || !slices.Contains([]string{"", "system", "serif", "sans", "mono"}, p.ReaderFont) || p.ReadingWidth != 0 && (p.ReadingWidth < 400 || p.ReadingWidth > 1200) || p.ReadingScale != 0 && (p.ReadingScale < 80 || p.ReadingScale > 200) || p.ReadingLeading != 0 && (p.ReadingLeading < 110 || p.ReadingLeading > 240) || p.ReadingGap < 0 || p.ReadingGap > 60 {
		return platform.Bad("Choose supported reading and experience settings")
	}
	if p.Accent != "" && !profilemodel.PreferenceAccent.MatchString(p.Accent) || !slices.Contains([]string{"", "off", "light", "medium", "strong"}, p.Haptics) {
		return platform.Bad("Check accent and feedback")
	}
	for app, accent := range p.AppAccents {
		if !slices.Contains(profilemodel.LauncherApps, app) || !profilemodel.PreferenceAccent.MatchString(accent) {
			return platform.Bad("Check app accent")
		}
	}
	for app, theme := range p.AppThemes {
		if !slices.Contains(profilemodel.LauncherApps, app) || !slices.Contains(profilemodel.PreferenceThemes, theme) {
			return platform.Bad("Check app theme")
		}
	}
	if p.Locale != "en" || !finance.ValidLabel(p.Region, 50) || !finance.ValidLabel(p.Bio, 400) {
		return platform.Bad("Choose English, a region and a one-line biography up to 400 characters")
	}
	if !finance.ValidLabel(p.TimeZone, 80) || (!strings.Contains(p.TimeZone, "/") && p.TimeZone != "UTC") {
		return platform.Bad("Choose an IANA time zone")
	}
	if _, err := time.LoadLocation(p.TimeZone); err != nil {
		return platform.Bad("Choose a known time zone")
	}
	if !slices.Contains([]string{"auto", "dmy", "mdy", "iso"}, p.DateFormat) || !slices.Contains([]string{"auto", "latin", "arabic"}, p.NumberFormat) ||
		!slices.Contains([]string{"", "standard", "compact", "comfortable", "spacious"}, p.Density) ||
		!slices.Contains([]string{"", "system", "reduced", "subtle", "expressive"}, p.Motion) ||
		!slices.Contains([]string{"dark", "light", "system", "obsidian", "nordic", "graphite"}, p.Theme) || p.FontScale < 85 || p.FontScale > 160 || p.OfflineMB < 0 || p.OfflineMB > 4096 {
		return platform.Bad("Check display preferences and storage limit")
	}
	if p.QuietFrom != "" || p.QuietTo != "" {
		for _, hm := range []string{p.QuietFrom, p.QuietTo} {
			if _, err := time.Parse("15:04", hm); err != nil || len(hm) != 5 {
				return platform.Bad("Use HH:mm for both quiet hours")
			}
		}
	}
	if p.DefaultApp != "home" && !slices.Contains(profilemodel.LauncherApps, p.DefaultApp) {
		return platform.Bad("Choose a start screen")
	}
	for _, group := range [][]string{p.Favorites, p.AppOrder} {
		seen := map[string]bool{}
		for _, id := range group {
			if seen[id] || !slices.Contains(profilemodel.LauncherApps, id) {
				return platform.Bad("Choose available apps only once")
			}
			seen[id] = true
		}
	}
	return nil
}
