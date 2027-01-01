package records

import (
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"strings"
	"time"
)

func LifeScores(app string, days []healthmodel.HealthDay, goals map[string]float64, log *dailymodel.LifeLog, today string) []platform.Fields {
	var rows []platform.Fields
	for _, d := range days {
		values := d.Values
		if d.Day > today {
			continue
		}
		previous := log.Days[d.Day]
		score := dailymodel.LifeScore{ExperimentXP: previous.ExperimentXP, Bonus: previous.Bonus, Pause: previous.Pause, Morning: values["morning"] > 0}
		award := func(skill int, title string, n int, ok bool) {
			if ok {
				score.Skills[skill] += n
			}
			if d.Day == today {
				rows = append(rows, platform.Fields{"title": title, "text": dailymodel.LifeSkills[app][skill], "xp": n, "earned": ok})
			}
		}
		if app == "health" {
			if n := goals["steps"]; n > 0 {
				award(0, "Meet your walking goal", 50, values["steps"] >= n)
			}
			score.KM = math.Max(0, values["Walking km"])
			if score.KM == 0 && values["steps"] > 0 {
				score.KM = values["steps"] * 0.00072
			}
			award(1, "Complete a workout", 75, values["exercise"] > 0)
			award(2, "Record a meal", 10, values["kcal"] > 0 || values["meals"] > 0)
			if n := goals["protein"]; n > 0 {
				award(2, "Meet your protein target", 40, values["protein"] >= n)
			}
			if n := goals["water"]; n > 0 {
				award(3, "Reach your hydration target", 40, values["water"] >= n)
			}
			award(4, "Follow your evening routine", 30, values["windDown"] > 0)
			award(5, "Take a meditation break", 25, values["meditation"] > 0)
		} else {
			score.Sessions = int(values["sessions"])
			if score.Sessions == 0 && values["focus"] > 0 {
				score.Sessions = 1
			}
			award(0, "Finish a focus session", 30, score.Sessions > 0)
			award(1, "Finish a priority task", 40, values["priority"] > 0)
			award(2, "Plan tomorrow", 15, values["tomorrow"] > 0)
			award(3, "Take a scheduled break", 15, values["breaks"] > 0)
			award(4, "Complete your priorities", 75, values["priorities"] > 0 && values["priority"] >= values["priorities"])
			award(5, "Finish work on schedule", 30, values["planned"] > 0 && values["work"] > 0 && values["work"] <= values["planned"] && d.Day < today)
		}
		if app == "daily" {
			award(5, "Stay within your social media budget", 50, values["budgetTracked"] > 0 && values["overBudget"] == 0 && d.Day < today)
			award(2, "Complete your weekly review", 50, log.Reviews[dailymodel.LifeWeek(d.Day)] && d.Day == dailymodel.LifeWeek(d.Day))
		}
		score.Rest = previous.Rest || values["rest"] > 0 || (d.Day == today && log.Mode == "Recovery")
		if score.Rest && app == "health" {
			award(4, "Planned recovery", 50, values["exercise"] == 0 && d.Day < today)
		}
		if score.Xp() > 0 || score.KM > 0 || score.Rest || score.Pause || score.Morning {
			log.Days[d.Day] = score
		} else {
			delete(log.Days, d.Day)
		}
	}
	slices.SortStableFunc(rows, func(i, j platform.Fields) int {
		if i["earned"] == j["earned"] {
			return 0
		}
		if i["earned"] == true {
			return -1
		}
		return 1
	})
	return rows
}

func lifeStats(days []healthmodel.HealthDay, key string, start, last string) (float64, int, []float64) {
	total := 0.
	count := 0
	series := []float64{}
	for _, d := range days {
		if d.Day < start || d.Day > last {
			continue
		}
		if n, ok := d.Values[key]; ok {
			total += n
			count++
			series = append(series, n)
		} else {
			series = append(series, -1)
		}
	}
	return total, count, series
}

func LifeQuestInfo(q dailymodel.LifeQuest, days []healthmodel.HealthDay, today string) (int, int, []float64, []float64) {
	n, observed := 0, 0
	a, b := []float64{}, []float64{}
	for _, d := range days {
		if d.Day < q.Start || d.Day >= dailymodel.LifeShift(q.Start, q.Days) || d.Day > today {
			continue
		}
		v, ok := d.Values[q.Metric]
		if !ok {
			continue
		}
		hit := v >= q.Threshold
		if q.Metric == "screen" || q.Metric == "social" || q.Metric == "night" || q.Metric == "switches" {
			if d.Day == today {
				continue
			}
			hit = v <= q.Threshold
		}
		observed++
		if hit {
			n++
		}
		if out, ok := d.Values[q.Outcome]; ok && d.Day < today {
			if hit {
				a = append(a, out)
			} else {
				b = append(b, out)
			}
		}
	}
	return n, observed, a, b
}

func LifeDayValues(days []healthmodel.HealthDay) map[string]map[string]float64 {
	byDay := map[string]map[string]float64{}
	for _, d := range days {
		byDay[d.Day] = d.Values
	}
	return byDay
}

func LifeAddTasks(days []healthmodel.HealthDay, items []platform.AppItem, records []DailyRecord, focus dailymodel.FocusState, loc *time.Location) {
	idx := LifeDayValues(days)
	for i, r := range records {
		at := time.UnixMilli(r.Start).In(loc)
		key := dailymodel.LifeKey(at)
		if r.Kind == "completion" && at.Hour() < 10 && idx[key] != nil {
			idx[key]["morning"]++
		}
		if r.Kind == "plan" || r.Kind == "task" || r.Kind == "block" {
			if v := idx[dailymodel.LifeShift(key, -1)]; v != nil && i < len(items) && items[i].Owned && dailymodel.LifeKey(items[i].Created.In(loc)) == dailymodel.LifeShift(key, -1) {
				v["tomorrow"]++
			}
		}
		if v := idx[key]; v != nil {
			switch r.Kind {
			case "task":
				if r.Priority == "High" || r.Priority == "high" || r.Priority == "urgent" {
					v["priorities"]++
					if r.Done {
						v["priority"]++
					}
				}
				if r.Done {
					v["tasks"]++
				}
			case "block":
				if r.Done && strings.EqualFold(r.Category, "break") {
					v["breaks"]++
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, r := range focus.History {
		key := fmt.Sprintf("%s/%d/%d", r.Session, r.Round, r.At)
		if seen[key] {
			continue
		}
		seen[key] = true
		if v := idx[dailymodel.LifeKey(time.UnixMilli(r.At).In(loc))]; v != nil {
			v["sessions"]++
		}
	}
	for _, d := range days {
		if d.Values["tasks"] > d.Values["completed"] {
			d.Values["completed"] = d.Values["tasks"]
		}
	}
}

func LifeFree(now time.Time, records []DailyRecord) (int, string) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := now.UnixMilli()
	gap := 60
	next := ""
	for _, r := range records {
		if !slices.Contains([]string{"event", "appointment", "shift", "block"}, r.Kind) || r.Done {
			continue
		}
		from, to, ok := DailyOccurs(r, today)
		if !ok || to <= start {
			continue
		}
		n := max(0, int((from-start)/60000)-max(5, r.Before))
		if n < gap {
			gap = n
			next = r.Title
		}
	}
	return gap, next
}

func LifePanels(a platform.AppRequest, lg dailymodel.LifeLog, days []healthmodel.HealthDay, today string, now time.Time, km float64, month int, skill [6]int, extra float64) ([]*dailymodel.LifePanel, error) {
	health := a.App == "health"
	skills := dailymodel.Panel("Your skills", "Each 100 XP unlocks another skill level.")
	activity := []string{"Focus sessions", "Priority tasks", "Planning ahead", "Scheduled breaks", "Complete your priorities", "Finishing work on time"}
	if health {
		activity = []string{"Walking goals", "Workouts", "Meal logging and targets", "Hydration goals", "Evening routines and recovery", "Meditation"}
	}
	for i, name := range dailymodel.LifeSkills[a.App] {
		n := skill[i]
		skills.Row(name+" · Lv "+fmt.Sprint(1+n/100), fmt.Sprintf("%s · %d XP", activity[i], n), dailymodel.LifeBar(float64(n%100), 100))
	}
	pace := dailymodel.Panel("Your pace", "Choose active days per week. Recovery, light and vacation weeks protect your streak. Change pace at any time.")
	for _, m := range []string{"Standard", "Light week", "Recovery", "Vacation"} {
		pace.Row(m, map[bool]string{true: "Active", false: "Choose pace"}[m == lg.Mode], dailymodel.LifeAction("mode", m))
	}
	pace.Row("Weekly goal", fmt.Sprintf("%d active days", lg.Goal), dailymodel.LifeAction("goal", fmt.Sprint(lg.Goal)))
	sets := []string{"focus", "completed", "screen"}
	if health {
		sets = []string{"steps", "meditation"}
	}
	quests := dailymodel.Panel("Try a challenge", "Build a habit over seven days. Adjust the target to suit you. Only one challenge runs at a time.")
	if q := lg.Challenge; q.Start != "" {
		n, obs, _, _ := LifeQuestInfo(q, days, today)
		status := fmt.Sprintf("%d / %d days · %d observed · through %s", n, q.Target, obs, dailymodel.LifeShift(q.Start, q.Days-1))
		if strings.HasPrefix(q.Question, "earned/") {
			status = "Completed · 100 XP earned"
		} else if today >= dailymodel.LifeShift(q.Start, q.Days) {
			status = "Finished · choose another when ready"
		}
		quests.Row("Your challenge · "+dailymodel.LifeTarget(q.Metric, q.Threshold), status, dailymodel.LifeBar(float64(n), float64(q.Target)))
		quests.Row("Dismiss challenge", "Keep previously earned XP", dailymodel.LifeAction("challenge", ""))
	}
	for _, k := range sets {
		sum, n, _ := lifeStats(days, k, dailymodel.LifeShift(today, -7), dailymodel.LifeShift(today, -1))
		if n == 0 && k == "screen" {
			continue
		}
		avg := sum / float64(max(1, n))
		target := math.Max(1, math.Round(avg))
		switch k {
		case "focus":
			target = max(10, target)
		case "steps":
			if n == 0 {
				target = 1000
			}
		case "screen":
			target = max(1, target-15)
		case "meditation":
			target = max(3, target)
		}
		base := "Set a comfortable starting point"
		if n > 0 {
			base = fmt.Sprintf("Recent average %s%s · %d days recorded", dailymodel.LifeNum(avg), dailymodel.LifeUnit(k), n)
		}
		quests.Row(dailymodel.LifeTarget(k, target), base+" · +100 XP", dailymodel.LifeAction("challenge", k), platform.Fields{"threshold": target, "goal": min(lg.Goal, 5)})
	}
	season := dailymodel.Panel("Monthly season", "Optional cosmetics. Unlocks stay with you after the season ends.")
	themes := []string{"Fresh Beginnings", "Consistency", "Momentum", "Endurance", "Discovery", "Rhythm", "Balance", "Exploration", "Curiosity", "Resilience", "Reflection", "Celebration"}
	if lg.Season == "On" {
		season.Row(themes[int(now.Month())-1], fmt.Sprintf("%d XP this month", month), dailymodel.LifeBar(float64(month), 1000))
		for i, label := range []string{"Aurora", "Sunset", "Ocean"} {
			amount := []int{150, 500, 1000}[i]
			open := dailymodel.LifeUnlock(lg, amount)
			if open {
				season.Row(label, "Apply earned color and frame", dailymodel.LifeAction("theme", label))
			} else {
				season.Row(label, fmt.Sprintf("Earn %d XP in one month", amount))
			}
		}
		season.Row("Original colors", "Reset your frame", dailymodel.LifeAction("theme", "Default"))
	}
	season.Row(map[bool]string{true: "Pause seasons", false: "Enable seasons"}[lg.Season == "On"], "Your progress stays with you", dailymodel.LifeAction("season", ""))
	team := dailymodel.Panel("Together", "Only your opt-in contribution counts. Household members see a combined total, never route or task details. Contributions start when you join.")

	goals := []struct {
		kind, label, unit string
		goal              float64
	}{{"focus", "Focus sessions", " sessions", 100}, {"study", "Academy sessions", " sessions", 50}, {"walk", "Walking expedition", " km", 100}}
	team.Note = "One active goal here. Share a monthly total starting on your join date. Changing goals removes your previous contribution. No names, titles or private details."
	for _, g := range goals {
		if (g.kind == "walk") != health {
			continue
		}
		if lg.Team == g.kind {
			n, e := dailymodel.LifeTeam(a, lg, today, extra)
			if e != nil {
				return nil, e
			}
			team.Row(g.label, dailymodel.LifeNum(n)+" / "+dailymodel.LifeNum(g.goal)+g.unit+" this month", dailymodel.LifeBar(n, g.goal))
			team.Row("Leave shared goal", "Remove your contribution", dailymodel.LifeAction("team", ""))
		} else if !a.Restricted {
			label := "Join " + g.label
			if lg.Team != "" {
				label = "Switch to " + g.label
			}
			team.Row(label, "Together · "+dailymodel.LifeNum(g.goal)+g.unit+" this month", dailymodel.LifeAction("team", g.kind))
		}
	}
	if lg.Team == "study" {
		team.Row("Open Academy", "Complete study sessions to contribute.", platform.Fields{"app": "learning"})
	}
	if a.Restricted && lg.Team == "" {
		team.Row("Group goals unavailable", "This profile uses private progress only.")
	}
	result := []*dailymodel.LifePanel{quests, skills, pace, season, team}
	if health {
		result = append([]*dailymodel.LifePanel{dailymodel.LifeTrip(lg, km)}, result...)
	}
	return result, nil
}
