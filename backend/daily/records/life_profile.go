package records

import (
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"slices"
	"time"
)

func LifeReview(l dailymodel.LifeLog, days []healthmodel.HealthDay, today, tab string) []*dailymodel.LifePanel {
	if tab == "lab" {
		p := dailymodel.Panel("Personal experiments", "Compare days on either side of a threshold. Try a week or two. Missing data and incomplete days are excluded. Cross-app measures require sharing in the coach settings.")
		q := l.Experiment
		if q.Start != "" {
			_, _, yes, no := LifeQuestInfo(q, days, today)
			start, _ := time.Parse(time.DateOnly, q.Start)
			todayDate, _ := time.Parse(time.DateOnly, today)
			span := min(q.Days, int(todayDate.Sub(start).Hours()/24)+1)
			title := q.Question
			if title == "" {
				title = "Does " + q.Metric + " relate to " + q.Outcome + "?"
			}
			p.Row(title, fmt.Sprintf("%s · %d / %d days · through %s", dailymodel.LifeTarget(q.Metric, q.Threshold), span, q.Days, dailymodel.LifeShift(q.Start, q.Days-1)), dailymodel.LifeBar(float64(span), float64(q.Days)))
			for i, series := range [][]float64{yes, no} {
				text := "No comparable days yet"
				if len(series) > 0 {
					text = fmt.Sprintf("Mean %s · %s%s across %d days", q.Outcome, dailymodel.LifeNum(dailymodel.DailyMean(series)), dailymodel.LifeUnit(q.Outcome), len(series))
				}
				p.Row([]string{"Threshold met", "Other recorded days"}[i], text, platform.Fields{"bars": series})
			}
			if len(yes) >= 3 && len(no) >= 3 {
				delta := dailymodel.DailyMean(yes) - dailymodel.DailyMean(no)
				p.Row("Observed difference · association only", fmt.Sprintf("%+.1f%s in %s on days meeting your threshold. Workload, weekends and changes in sleep can also influence this. Repeat under similar conditions before drawing conclusions.", delta, dailymodel.LifeUnit(q.Outcome), q.Outcome))
			} else {
				p.Row("Too few comparable days", "Aim for at least three days in each group before comparing averages. Do not change safe habits to create a comparison.")
			}
			p.Row("End this experiment", "Keep your source records", dailymodel.LifeAction("experiment", ""))
		}
		p.Row("Design an experiment", "Choose a question, measures and duration. A new experiment replaces the current comparison.", dailymodel.LifeAction("design", ""))
		return []*dailymodel.LifePanel{p}
	}
	p := dailymodel.Panel("Seven days in review", dailymodel.LifeShift(today, -6)+" – "+today+" · compared with the previous seven days")
	best := dailymodel.Panel("Personal records", "Best recorded day in the past six weeks. Blank bars indicate missing data.")
	xp := 0
	bars := []float64{}
	for i := 6; i >= 0; i-- {
		s := l.Days[dailymodel.LifeShift(today, -i)]
		xp += s.Xp()
		bars = append(bars, float64(s.Xp()))
	}
	p.Row(fmt.Sprintf("%d XP", xp), "Your progress · oldest to newest", platform.Fields{"bars": bars})
	for _, key := range []string{"Walking km", "steps", "exercise", "focus", "completed", "screen", "sleep", "water", "meditation", "mood", "work", "protein"} {
		sum, n, v := lifeStats(days, key, dailymodel.LifeShift(today, -6), today)
		old, m, _ := lifeStats(days, key, dailymodel.LifeShift(today, -13), dailymodel.LifeShift(today, -7))
		unit := dailymodel.LifeUnit(key)
		if n > 0 {
			label := fmt.Sprintf("%d of 7 days · no earlier comparison", n)
			if m > 0 {
				label = fmt.Sprintf("%d of 7 days · %+.1f%s per observed day", n, sum/float64(n)-old/float64(m), unit)
			}
			amount := dailymodel.LifeNum(sum) + unit
			if key == "sleep" || key == "mood" || key == "water" || key == "protein" {
				amount = dailymodel.LifeNum(sum/float64(n)) + unit + " avg"
			}
			p.Row(key+" · "+amount, label, platform.Fields{"bars": v})
		}
		if !slices.Contains([]string{"Walking km", "steps", "completed", "focus"}, key) {
			continue
		}
		_, n, series := lifeStats(days, key, dailymodel.LifeShift(today, -41), today)
		if n > 0 {
			record := slices.Max(series)
			date := days[slices.Index(series, record)].Day
			best.Row(key+" · "+dailymodel.LifeNum(record)+unit, date, platform.Fields{"bars": series, "record": date == today})
		}
	}
	if len(best.Rows) == 0 {
		best.Row("No records yet", "Add an activity to begin.")
	}
	if !l.Reviews[dailymodel.LifeWeek(today)] {
		p.Row("Finish weekly review", "One completion per week", dailymodel.LifeAction("review", ""))
	} else {
		p.Row("Week reviewed", "See you next week")
	}
	return []*dailymodel.LifePanel{p, best}
}
