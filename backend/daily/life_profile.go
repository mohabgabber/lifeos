package daily

import (
	"encoding/json"
	"fmt"
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/games"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"slices"
	"strings"
)

func lifeProfile(s *platform.Server, a platform.AppRequest, l dailymodel.LifeLog, today string, out platform.Fields) error {
	p := dailymodel.Panel("Your LifeOS profile", "Private to you. Protected apps and other members’ data are excluded.")
	badges := dailymodel.Panel("Badge collection", "Choose an earned badge for this profile. Keep playing to discover hidden badges.")
	total := 0
	selected := ""
	best := 0
	records := dailymodel.Panel("Records", "Four weeks of progress in available apps")
	badge := func(name, tier, description string, at, goal int) {
		text := fmt.Sprintf("%s · %s · %d/%d", tier, description, min(at, goal), goal)
		if at >= goal {
			if l.Pin == name {
				selected = name
				name = "★ " + name
			}
			badges.Row(name, text, dailymodel.LifeAction("pin", strings.TrimPrefix(name, "★ ")), platform.Fields{"tier": tier})
		} else {
			badges.Row(name, text, dailymodel.LifeBar(float64(at), float64(goal)), platform.Fields{"tier": tier})
		}
	}
	for _, app := range []string{"daily", "health", "learning", "hobbies", "projects"} {
		b, ok, e := dailymodel.WellbeingSource(s, a, app, a.App != app)
		if e != nil {
			return e
		}
		if !ok {
			continue
		}
		values := map[string]int{}
		label := map[string]string{"daily": "Daily", "health": "Health", "hobbies": "Games", "learning": "Academy", "projects": "Projects"}[app]
		n := 0
		switch app {
		case "health", "daily":
			current := l
			if app != a.App {
				current = dailymodel.LifeLog{}
				e = dailymodel.LifePrivate(b, "life-progress", func(x platform.AppItem) error { return json.Unmarshal(x.Data, &current) })
				if e != nil {
					return e
				}
			}
			count, _, _, _, km, _ := dailymodel.LifeSummary(current, today)
			n = count
			sessions, workouts, evening, morning := 0, 0, 0, 0
			var dates []string
			for key, d := range current.Days {
				values[key] = d.Xp()
				sessions += d.Sessions
				if d.Morning {
					morning++
				}
				if d.Skills[1] > 0 {
					workouts++
				}
				if d.Skills[4] == 30 {
					evening++
				}
				if d.Xp() > 0 {
					dates = append(dates, key)
				}
			}
			if app == "daily" {
				badge("Early Bird", "Rare", "Morning routines", morning, 10)
				badge("Deep Thinker", "Epic", "Focus sessions", sessions, 100)
			} else {
				badge("Explorer", "Rare", "Walking km including estimates", int(km), 100)
				badge("Iron Discipline", "Epic", "Workout days", workouts, 50)
				badge("Night Ritual", "Common", "Evening routines", evening, 7)
			}
			slices.Sort(dates)
			for i := 1; i < len(dates); i++ {
				if dates[i] > dailymodel.LifeShift(dates[i-1], 7) {
					best++
					break
				}
			}
		case "learning":
			var j academymodel.AcademyJourney
			e = dailymodel.LifePrivate(b, "academy-journey", func(x platform.AppItem) error { return json.Unmarshal(x.Data, &j) })
			n = j.XP
			values = j.Days
			badge("Scholar", "Legendary", "Lessons completed", j.Total["lesson"], 100)
			records.Row("Cards reviewed", fmt.Sprintf("%d recorded reviews", j.Total["review"]))
		case "hobbies":
			var c games.CareerStats
			e = dailymodel.LifePrivate(b, "career", func(x platform.AppItem) error { return json.Unmarshal(x.Data, &c) })
			n = c.XP
			values = c.Day
		case "projects":
			e = lifeProjectHistory(b, func(_ platform.AppItem, task projectsmodel.ProjectTask) error {
				d := task.Completed[:10]
				if d <= today && values[d] < 100 {
					n += 10
					values[d] += 10
				}
				return nil
			})
		}
		if e != nil {
			return e
		}
		series := []float64{}
		for i := 27; i >= 0; i-- {
			key := dailymodel.LifeShift(today, -i)
			if v, ok := values[key]; ok {
				series = append(series, float64(v))
			} else {
				series = append(series, -1)
			}
		}
		records.Row(label+" · "+fmt.Sprint(n)+" XP", "Last 28 days", platform.Fields{"bars": series, "app": app})
		total += n
	}
	if best > 0 {
		badge("Fresh Start", "Rare", "Returned after a break", 1, 1)
	}
	p.Row(fmt.Sprintf("Level %d · %d XP", total/500+1, total), fmt.Sprintf("%d XP to the next level", 500-total%500), dailymodel.LifeBar(float64(total%500), 500))
	if selected != "" {
		p.Row("★ "+selected, "Remove featured badge", dailymodel.LifeAction("pin", ""))
	}
	out["panels"] = []*dailymodel.LifePanel{p, badges, records}
	return nil
}
