package records

import (
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

type DailyAppTimes map[string]*dailymodel.DailyAppTime

func (apps DailyAppTimes) app(name string) *dailymodel.DailyAppTime {
	if apps[name] == nil {
		apps[name] = &dailymodel.DailyAppTime{Package: name}
	}
	return apps[name]
}

func dailyAppSettings(items []platform.AppItem, records []DailyRecord) DailyAppTimes {
	apps := DailyAppTimes{}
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
			if a.CategoryID == "" || row.Changed.After(a.CategoryChanged) {
				a.Category, a.CategoryID, a.CategoryChanged = v.Category, row.ID, row.Changed
			}
		case "budget":
			a := apps.app(v.Title)
			if a.BudgetID == "" || row.Changed.After(a.BudgetChanged) {
				a.BudgetID, a.BudgetChanged = row.ID, row.Changed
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
func (apps DailyAppTimes) Observe(phone DailyRecord, age, window int, values map[string]float64) {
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
			app.WeekDays++
			if over {
				app.WeekOver++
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

func (apps DailyAppTimes) report(date time.Time, count int, prefs DailyRecord) dailymodel.DailyUsageReview {
	result := dailymodel.DailyUsageReview{Apps: []*dailymodel.DailyAppTime{}, Window: (count - 1) / 2}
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
	if !prefs.Permits("appReview") || slices.Contains(prefs.Steps, "appBudget") || prefs.Options["dismiss/appBudget"] == date.Format(time.DateOnly) {
		return result
	}
	for _, app := range result.Apps {
		if app.WeekDays >= 5 && app.WeekOver >= 4 && (result.Review == nil || result.Review.Over < app.WeekOver) {
			result.Review = &dailymodel.DailyLimitReview{Package: app.Package, Limit: app.Limit, Days: app.WeekDays, Over: app.WeekOver, From: date.AddDate(0, 0, -min(7, count-1)).Format(time.DateOnly), To: date.AddDate(0, 0, -1).Format(time.DateOnly)}
		}
	}
	return result
}
