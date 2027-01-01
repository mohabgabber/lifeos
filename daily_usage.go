package main

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// Each row compares observations against the current allowance. An absent
// package is unknown: Android can return a partial or truncated breakdown.
type dailyAppTime struct {
	Package                        string   `json:"package"`
	Category                       string   `json:"category,omitempty"`
	CategoryID                     string   `json:"categoryId,omitempty"`
	BudgetID                       string   `json:"budgetId,omitempty"`
	Limit                          float64  `json:"limit,omitempty"`
	Minutes                        float64  `json:"minutes"`
	Launches                       int      `json:"launches"`
	Today                          *float64 `json:"today,omitempty"`
	Days                           int      `json:"days"`
	Complete                       int      `json:"complete"`
	Over                           int      `json:"over"`
	Earlier                        float64  `json:"earlier"`
	Recent                         float64  `json:"recent"`
	EarlierDays                    int      `json:"earlierDays"`
	RecentDays                     int      `json:"recentDays"`
	categoryChanged, budgetChanged time.Time
	weekDays, weekOver             int
}
type dailyUsageReview struct {
	Apps   []*dailyAppTime   `json:"apps"`
	Window int               `json:"window"`
	Review *dailyLimitReview `json:"review,omitempty"`
}
type dailyLimitReview struct {
	Package string  `json:"package"`
	Limit   float64 `json:"limit"`
	Days    int     `json:"days"`
	Over    int     `json:"over"`
	From    string  `json:"from"`
	To      string  `json:"to"`
}
type dailyAppTimes map[string]*dailyAppTime

func (apps dailyAppTimes) app(name string) *dailyAppTime {
	if apps[name] == nil {
		apps[name] = &dailyAppTime{Package: name}
	}
	return apps[name]
}

func dailyAppSettings(items []appItem, records []dailyRecord) dailyAppTimes {
	apps := dailyAppTimes{}
	if len(items) != len(records) {
		return apps
	}
	for i, v := range records {
		row := items[i]
		if !row.Owned || v.Shared || v.Title == "" || v.Done {
			continue
		}
		switch v.Kind {
		case "classification":
			a := apps.app(v.Title)
			if a.CategoryID == "" || row.Changed.After(a.categoryChanged) {
				a.Category, a.CategoryID, a.categoryChanged = v.Category, row.ID, row.Changed
			}
		case "budget":
			a := apps.app(v.Title)
			if a.BudgetID == "" || row.Changed.After(a.budgetChanged) {
				a.BudgetID, a.budgetChanged = row.ID, row.Changed
				a.Limit = 0
				if v.Value > 0 && v.Value <= 1440 {
					a.Limit = v.Value
				}
			}
		}
	}
	return apps
}

// Use the same single phone snapshot as the screen-time chart. Compare two
// adjacent equal windows of completed local days, excluding today's partial.
func (apps dailyAppTimes) observe(phone dailyRecord, age, window int, values map[string]float64) {
	for k, n := range phone.Values {
		name, ok := strings.CutPrefix(k, "app:")
		if !ok || name == "" || n < 0 || n > 1620 {
			continue
		}
		app := apps.app(name)
		category := app.Category
		if category == "" {
			category = "Unclassified"
		}
		prefix := "Phone · "
		if strings.HasPrefix(name, "PC · ") {
			prefix = "PC · "
		}
		values[prefix+category] += n
		// Respect explicit classifications (including business use). Don't
		// double-count browser tabs or classify all communication as social.
		if strings.EqualFold(category, "Social media") || strings.EqualFold(category, "Social") ||
			app.Category == "" && slices.Contains([]string{"com.instagram.android", "com.facebook.katana", "com.zhiliaoapp.musically", "com.twitter.android", "com.reddit.frontpage", "com.snapchat.android", "com.instagram.barcelona"}, name) {
			values["social"] += n
			if age > 0 && app.Limit > 0 {
				values["budgetTracked"]++
				if n > app.Limit {
					values["overBudget"]++
				}
			}
		}
		app.Days++
		app.Minutes += n
		if launches := phone.Values["launch:"+name]; launches > 0 && launches <= 100000 {
			app.Launches += int(launches)
		}
		if age == 0 {
			app.Today = &n
			continue
		}
		app.Complete++
		over := app.Limit > 0 && n > app.Limit
		if over {
			app.Over++
		}
		if age <= 7 {
			app.weekDays++
			if over {
				app.weekOver++
			}
		}
		if age <= window {
			app.Recent += n
			app.RecentDays++
		} else if age <= window*2 {
			app.Earlier += n
			app.EarlierDays++
		}
	}
}

func (apps dailyAppTimes) report(date time.Time, count int, prefs dailyRecord) dailyUsageReview {
	result := dailyUsageReview{Apps: []*dailyAppTime{}, Window: (count - 1) / 2}
	for _, app := range apps {
		if app.Days == 0 && app.BudgetID == "" {
			continue
		}
		app.Minutes = math.Round(app.Minutes*100) / 100
		if app.RecentDays > 0 {
			app.Recent = math.Round(app.Recent*10/float64(app.RecentDays)) / 10
		}
		if app.EarlierDays > 0 {
			app.Earlier = math.Round(app.Earlier*10/float64(app.EarlierDays)) / 10
		}
		result.Apps = append(result.Apps, app)
	}
	sort.Slice(result.Apps, func(i, j int) bool {
		a, b := result.Apps[i], result.Apps[j]
		if a.Minutes == b.Minutes {
			return a.Package < b.Package
		}
		return a.Minutes > b.Minutes
	})
	if !prefs.permits("appReview") || slices.Contains(prefs.Steps, "appBudget") || prefs.Options["dismiss/appBudget"] == date.Format(time.DateOnly) {
		return result
	}
	for _, app := range result.Apps {
		if app.weekDays >= 5 && app.weekOver >= 4 && (result.Review == nil || result.Review.Over < app.weekOver) {
			result.Review = &dailyLimitReview{Package: app.Package, Limit: app.Limit, Days: app.weekDays, Over: app.weekOver, From: date.AddDate(0, 0, -min(7, count-1)).Format(time.DateOnly), To: date.AddDate(0, 0, -1).Format(time.DateOnly)}
		}
	}
	return result
}
