package records

import (
	dailymodel "lifeos/backend/daily/model"
	"strings"
	"time"
)

type DeviceSample struct {
	External string      `json:"external"`
	Entry    DailyRecord `json:"entry"`
}

// Reconstruct the allowed operation from a reading. There is no item id,
// change command, reminder, audience, rule, or caller-selected mutation id.
func (m DeviceSample) Source(now time.Time) string {
	v := m.Entry
	retention := 12 * 24 * time.Hour
	if v.Kind == "browser" {
		retention = 365 * 24 * time.Hour
	}
	if !dailymodel.DailyKey.MatchString(m.External) || v.Start <= 0 || v.Start < now.Add(-retention).UnixMilli() ||
		v.End < v.Start || v.Shared || v.Done || v.Reminder != 0 || v.Before != 0 || v.After != 0 || v.Note != "" ||
		v.Repeat != "" || v.Run != nil || len(v.Flow)+len(v.Steps)+len(v.Options) != 0 {
		return ""
	}
	prefix := func(s string) bool { return strings.HasPrefix(m.External, s+"/") }
	if v.Kind == "event" && v.Source == "Android calendar" && prefix("calendar") && v.Start <= now.Add(31*24*time.Hour).UnixMilli() {
		return "calendar"
	}
	if v.Start > now.Add(5*time.Minute).UnixMilli() {
		return ""
	}
	if v.Source == "Phone sensor" && v.Kind == "measurement" && v.Category == "steps" && prefix("steps") && v.Value > 0 {
		return "phone"
	}
	if v.End > now.Add(5*time.Minute).UnixMilli() {
		return ""
	}
	switch v.Kind {
	case "browser":
		if v.Source == "Chrome" && prefix("chrome") && v.Title == "Browsing time" && v.Category == "" && v.Value == 0 && v.Unit == "" {
			return "browser"
		}
	case "sleep":
		switch {
		case v.Source == "Health Connect" && prefix("connect/sleep"):
			return "rest"
		case v.Source == "Sleep API" && prefix("sleep/gms") && (v.Confidence == "high estimate" || v.Confidence == "low estimate"):
			return "sleep"
		case v.Source == "Screen, charging and alarm" && prefix("fallback/night") && v.Confidence == "low estimate":
			return "fallback"
		}
	case "usage":
		if (v.Source == "Windows" && prefix("pc")) || (v.Source == "Android" && prefix("usage")) {
			return "usage"
		}
	case "activity":
		if v.Source == "Activity recognition" && prefix("movement") {
			return "movement"
		}
		if v.Source == "Health Connect" && prefix("connect/exercise") {
			return "training"
		}
	case "measurement":
		if v.Source == "Health Connect" && prefix("connect") && v.Start == v.End {
			switch v.Category {
			case "steps", "distance", "active kcal", "floors":
				return "training"
			case "resting heart", "breathing", "HRV":
				return "recovery"
			case "weight", "height", "heart", "oxygen", "body fat", "lean mass":
				return "vitals"
			}
		}
	}
	return ""
}
