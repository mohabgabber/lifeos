package main

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Only explicit choices cross devices. The classifier's input (titles, full
// URLs, searches) and the active-tab sample are never part of this schema.
type browserChoice struct {
	Value string `json:"value"`
	At    int64  `json:"at"`
}
type browserProfileRequest struct {
	Ticket  string                   `json:"ticket"`
	Member  string                   `json:"member"`
	Changes map[string]browserChoice `json:"changes"`
}

func validBrowserChoice(key string, c browserChoice, now int64) bool {
	if c.At < 1 || c.At > now+5*60*1000 {
		return false
	}
	if key == "titles" {
		return c.Value == "on" || c.Value == "off"
	}
	field, host, ok := strings.Cut(key, ":")
	if !ok || len(host) > 180 || !dailyBrowserHost.MatchString(host) || strings.Contains(host, "..") || strings.HasSuffix(host, ".local") {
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
func mergeBrowserChoices(saved, changes map[string]browserChoice, now int64) (bool, error) {
	if len(changes) > 4096 {
		return false, bad("Too many site preferences")
	}
	count := len(saved)
	for key, c := range changes {
		if !validBrowserChoice(key, c, now) {
			return false, bad("Invalid browser preference")
		}
		if _, ok := saved[key]; !ok {
			count++
		}
	}
	if count > 4096 {
		return false, bad("Too many site preferences")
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

func (a appRequest) browserProfile(proof string, in browserProfileRequest) (any, error) {
	if len(in.Ticket) != 43 || in.Member != a.ID {
		return nil, forbidden
	}
	key, e := a.personalSnapshot("browser-profile-key", deviceID(a.Session))
	if e != nil {
		return nil, e
	}
	var secret string
	if key.Version == 0 || json.Unmarshal(key.Data, &secret) != nil || secret != digest("browser-profile/"+proof+"/"+in.Ticket) {
		return nil, forbidden
	}
	row, e := a.personal("browser-profile", "classification")
	if e != nil {
		return nil, e
	}
	saved := map[string]browserChoice{}
	if row.Version > 0 {
		if e = json.Unmarshal(row.Data, &saved); e != nil {
			return nil, e
		}
	}
	now := time.Now().UnixMilli()
	changed, e := mergeBrowserChoices(saved, in.Changes, now)
	if e != nil {
		return nil, e
	}
	if changed {
		if _, e = a.save(row, saved); e != nil {
			return nil, e
		}
	}
	return fields{"member": a.ID, "accountName": a.Name, "choices": saved, "now": now}, nil
}
