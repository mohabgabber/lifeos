package model

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

// Only explicit choices cross devices. The classifier's input (titles, full
// URLs, searches) and the active-tab sample are never part of this schema.
type BrowserChoice struct {
	Value string `json:"value"`
	At    int64  `json:"at"`
}

type BrowserProfileRequest struct {
	Ticket  string                   `json:"ticket"`
	Member  string                   `json:"member"`
	Changes map[string]BrowserChoice `json:"changes"`
}

func ValidBrowserChoice(key string, c BrowserChoice, now int64) bool {
	if c.At < 1 || c.At > now+5*60*1000 {
		return false
	}
	if key == "titles" {
		return c.Value == "on" || c.Value == "off"
	}
	field, host, ok := strings.Cut(key, ":")
	if !ok || len(host) > 180 || !dailymodel.DailyBrowserHost.MatchString(host) || strings.Contains(host, "..") || strings.HasSuffix(host, ".local") {
		return false
	}
	switch field {
	case "category":
		return slices.Contains([]string{"Auto", "Work", "Learning", "Social", "Leisure", "Other"}, c.Value)
	case "productivity":
		return slices.Contains([]string{"Neutral", "Productive", "Distracting"}, c.Value)
	}
	return false
}

// Each field has its own revision so offline changes to independent sites
// merge. An Auto value is a tombstone for an earlier manual classification.
// Legacy imports use revision 1 and can only fill missing keys.
func MergeBrowserChoices(saved, changes map[string]BrowserChoice, now int64) (bool, error) {
	if len(changes) > 4096 {
		return false, platform.Bad("Too many site preferences")
	}
	count := len(saved)
	for key, c := range changes {
		if !ValidBrowserChoice(key, c, now) {
			return false, platform.Bad("Invalid browser preference")
		}
		if _, ok := saved[key]; !ok {
			count++
		}
	}
	if count > 4096 {
		return false, platform.Bad("Too many site preferences")
	}
	dirty := false
	for key, c := range changes {
		if c.At > saved[key].At {
			saved[key] = c
			dirty = true
		}
	}
	return dirty, nil
}

func BrowserProfile(a platform.AppRequest, proof string, in BrowserProfileRequest) (any, error) {
	if len(in.Ticket) != 43 || in.Member != a.ID {
		return nil, platform.Forbidden
	}
	key, e := a.PersonalSnapshot("browser-profile-key", platform.DeviceID(a.Session))
	if e != nil {
		return nil, e
	}
	var secret string
	if key.Version == 0 || json.Unmarshal(key.Data, &secret) != nil || secret != platform.Digest("browser-profile/"+proof+"/"+in.Ticket) {
		return nil, platform.Forbidden
	}
	row, e := a.Personal("browser-profile", "classification")
	if e != nil {
		return nil, e
	}
	saved := map[string]BrowserChoice{}
	if row.Version > 0 {
		if e = json.Unmarshal(row.Data, &saved); e != nil {
			return nil, e
		}
	}
	now := time.Now().UnixMilli()
	changed, e := MergeBrowserChoices(saved, in.Changes, now)
	if e != nil {
		return nil, e
	}
	if changed {
		if _, e = a.Save(row, saved); e != nil {
			return nil, e
		}
	}
	return platform.Fields{"member": a.ID, "accountName": a.Name, "choices": saved, "now": now}, nil
}
