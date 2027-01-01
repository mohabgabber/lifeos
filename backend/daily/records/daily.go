package records

import (
	dailymodel "lifeos/backend/daily/model"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

type DailyRecord struct {
	Browser    *homemodel.BrowserMix  `json:"browser,omitempty"`
	Flow       []dailymodel.DailyStep `json:"flow,omitempty"`
	Run        *dailymodel.DailyRun   `json:"run,omitempty"`
	Kind       string                 `json:"kind"`
	Title      string                 `json:"title"`
	Start      int64                  `json:"start"`
	End        int64                  `json:"end"`
	Zone       string                 `json:"zone"`
	Category   string                 `json:"category"`
	Note       string                 `json:"note"`
	Repeat     string                 `json:"repeat"`
	Priority   string                 `json:"priority"`
	Color      string                 `json:"color"`
	Source     string                 `json:"source"`
	Confidence string                 `json:"confidence"`
	Done       bool                   `json:"done"`
	Shared     bool                   `json:"shared"`
	Reminder   int                    `json:"reminder"`
	Before     int                    `json:"before"`
	After      int                    `json:"after"`
	Value      float64                `json:"value"`
	Unit       string                 `json:"unit"`
	Steps      []string               `json:"steps,omitempty"`
	Values     map[string]float64     `json:"values,omitempty"`
	Options    map[string]string      `json:"options,omitempty"`
}

type DailyChange struct {
	Token    string      `json:"token"`
	ID       string      `json:"id"`
	Version  int         `json:"version"`
	External string      `json:"external"`
	Remove   bool        `json:"remove"`
	Entry    DailyRecord `json:"entry"`
}

func (v *DailyRecord) Validate() error {
	if v.Kind != "browser" && v.Browser != nil {
		return platform.Bad("Browsing summaries require a browser entry")
	}
	if e := v.ValidateFocus(); e != nil {
		return e
	}
	if e := v.checkRoutine(); e != nil {
		return e
	}
	v.Title = strings.TrimSpace(v.Title)
	if !slices.Contains(dailymodel.DailyKinds, v.Kind) || v.Title == "" || len(v.Title) > 380 || len(v.Note) > 24000 || len(v.Category) > 180 || len(v.Unit) > 48 || len(v.Priority) > 32 || len(v.Color) > 32 || len(v.Source) > 64 || len(v.Confidence) > 32 || len(v.Zone) > 90 || v.Start < 0 || v.Start > 7258118400000 || v.End < v.Start || v.End-v.Start > int64(367*24*time.Hour/time.Millisecond) || v.Reminder < 0 || v.Reminder > 43200 || v.Before < 0 || v.After < 0 || v.Before > 1440 || v.After > 1440 || v.Value < -1e10 || v.Value > 1e10 {
		return platform.Bad("Check the Daily entry, times and amounts")
	}
	if v.Zone == "" || v.Zone == "Local" {
		return platform.Bad("Choose a time zone")
	}
	if _, e := time.LoadLocation(v.Zone); e != nil {
		return platform.Bad("Unknown time zone")
	}
	if v.Kind == "measurement" && v.Category == "" {
		return platform.Bad("Choose a measurement category")
	}
	if v.Shared && (v.Kind != "event" || v.Source != "manual" || len(v.Steps)+len(v.Values)+len(v.Options) != 0) {
		return platform.Bad("Only a manually shared calendar event can be visible to the household")
	}
	if !slices.Contains([]string{"", "none", "daily", "weekdays", "weekends", "weekly", "monthly", "yearly"}, v.Repeat) {
		return platform.Bad("Choose a repeat pattern")
	}
	if v.Repeat != "" && v.Repeat != "none" && v.Start == 0 {
		return platform.Bad("A repeating item needs a date")
	}
	if len(v.Options) > 220 || len(v.Steps) > 300 || len(v.Values) > 730 {
		return platform.Bad("This entry has too many fields")
	}
	for _, s := range v.Steps {
		if len(s) > 2000 {
			return platform.Bad("Shorten a step")
		}
	}
	for k, s := range v.Options {
		if len(k) > 200 || len(s) > 24000 {
			return platform.Bad("Shorten the setting")
		}
	}
	for k, n := range v.Values {
		if len(k) > 200 || n < -1e12 || n > 1e12 {
			return platform.Bad("Check the values")
		}
	}
	switch v.Kind {
	case "place":
		if v.Start <= 0 || v.End <= v.Start || v.End-v.Start > 24*60*60*1000 || v.Source != "Daily places" || v.Shared || len(v.Title) > 160 || len(v.Note) > 0 || len(v.Values)+len(v.Options)+len(v.Steps) > 0 {
			return platform.Bad("Only private, named visits up to one day are supported")
		}
	case "reflection":
		for _, key := range []string{"mood", "energy", "stress", "motivation"} {
			if n := v.Values[key]; n < 0 || n > 5 || n != float64(int(n)) {
				return platform.Bad("Use whole ratings from 1 to 5 or leave a rating empty")
			}
		}
	case "work", "sleep", "activity", "timeline", "block", "shift", "event", "appointment", "meditation":
		if v.Start == 0 || v.End <= v.Start {
			return platform.Bad("The end must follow the start")
		}
	case "budget":
		if v.Value < 1 || v.Value > 1440 || v.Value != float64(int(v.Value)) {
			return platform.Bad("Choose one to 1440 whole minutes per day")
		}
		v.Unit = "min"
	case "browser":
		if v.Source != "Chrome" || v.Start <= 0 || v.End <= v.Start || v.End-v.Start > 27*3600000 || len(v.Values) == 0 {
			return platform.Bad("Invalid browsing summary")
		}
		var minutes float64
		for k, n := range v.Values {
			host, ok := strings.CutPrefix(k, "site:")
			if !ok || !dailymodel.DailyBrowserHost.MatchString(host) || strings.Contains(host, "..") || n < 0 || n > 1620 {
				return platform.Bad("Invalid domain summary")
			}
			minutes += n
		}
		if !v.Browser.Valid(minutes) || !v.Browser.Bounded(v.Start, v.End) {
			return platform.Bad("Invalid browser category or switching summary")
		}
		if minutes*60000 > float64(v.End-v.Start)+1 {
			return platform.Bad("Browsing time exceeds the observed window")
		}
	case "usage":
		if (v.Source != "Android" && v.Source != "Windows") || v.Start == 0 || v.End <= v.Start || v.End-v.Start > 27*3600000 || v.Value < 0 || v.Value > 1620 {
			return platform.Bad("Check the usage interval")
		}
	case "rule":
		if v.Options["approved"] != "yes" {
			return platform.Bad("Review the rule before enabling it")
		}
	case "preferences":
		for k, s := range v.Options {
			if key, auto := strings.CutPrefix(k, "auto/"); auto && (!slices.Contains(dailymodel.DailyControlKeys, key) || s != "yes" && s != "no") {
				return platform.Bad("Choose a valid automation switch")
			}
		}
		if n := v.Options["patternDays"]; n != "" && !slices.Contains([]string{"5", "7", "10", "14"}, n) {
			return platform.Bad("Choose the minimum days for schedule suggestions")
		}
		if v.Options["mode"] != "" && !slices.Contains([]string{"Passive", "Assisted", "Proactive", "Custom"}, v.Options["mode"]) {
			return platform.Bad("Choose an automation mode")
		}
	}
	if v.Kind == "sleep" && v.End-v.Start > 48*3600000 {
		return platform.Bad("Check sleep times")
	}
	return nil
}

func (v DailyRecord) Permits(key string) bool {
	return v.Options["mode"] != "Passive" && (v.Options["mode"] != "Custom" || v.Options["auto/"+key] != "no")
}

func DailyTransient(v DailyRecord) bool {
	return slices.Contains([]string{"usage", "browser", "place", "timeline", "sleep", "work", "activity", "coffee", "measurement", "completion", "override", "meditation", "reflection"}, v.Kind)
}
