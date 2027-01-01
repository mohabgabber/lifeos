package model

import (
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	"math"
	"strings"
	"time"
)

type projectCounts struct{ Capacity, Tasks, Done, Blocked, Overdue, Estimated, Remaining, Logged, Week, Added, Postponed, Finished, LastFinished, LastMinutes, HistoricalWork, HistoricalCount int }

func (p ProjectData) Counts(now time.Time) projectCounts {
	s := projectCounts{Capacity: p.Hours * 60}
	week := dailymodel.PlanDateStr(now.AddDate(0, 0, -6))
	prior := dailymodel.PlanDateStr(now.AddDate(0, 0, -13))
	for _, t := range p.Tasks {
		if !t.Work() {
			continue
		}
		s.Tasks++
		s.Logged += t.Logged
		s.Estimated += t.Minutes
		s.Postponed += t.Postponed
		if t.Stage == "Done" {
			s.Done++
			if t.Completed >= week {
				s.Finished++
			} else if t.Completed >= prior {
				s.LastFinished++
			}
			if t.Logged > 0 {
				s.HistoricalWork += t.Logged
				s.HistoricalCount++
			}
			continue
		}
		s.Remaining += max(0, t.Minutes-t.Logged)
		if p.Blocked(t) {
			s.Blocked++
		}
		if t.Due != "" && t.Due < dailymodel.PlanDateStr(now) {
			s.Overdue++
		}
	}
	for _, e := range p.Log {
		if e.At >= prior && e.At < week {
			s.LastMinutes += e.Minutes
		}
		if e.At >= week {
			s.Week += e.Minutes
			if strings.HasPrefix(e.Text, "Added ") {
				s.Added++
			}
		}
	}
	return s
}

func (s projectCounts) Forecast(now time.Time, due string) string {
	if s.Tasks == s.Done && s.Tasks != 0 {
		return "All work complete"
	}
	if s.Finished == 0 || s.Tasks == 0 {
		return "Waiting for completed work to estimate delivery"
	}
	days := float64(s.Tasks-s.Done) * 7 / float64(s.Finished)
	if s.Week > 0 {
		days = math.Max(days, float64(s.Remaining)*7/float64(s.Week))
	}
	if s.Capacity > 0 {
		days = math.Max(days, float64(s.Remaining)*7/float64(s.Capacity))
	}
	estimate := func(scale float64) string {
		return dailymodel.PlanDateStr(now.AddDate(0, 0, int(math.Ceil(days*scale))))
	}
	label := "At this week's pace · " + estimate(.8) + " to " + estimate(1.2)
	if s.Blocked > 0 {
		label += fmt.Sprintf(" · %d blocked, subject to delays", s.Blocked)
	}
	if due != "" && estimate(1.2) > due {
		label += " · Deadline at risk"
	}
	return label
}

func (p ProjectData) Rank(t ProjectTask, now time.Time, window int) (int, string) {
	if t.Stage == "Done" || !t.Work() || p.Blocked(t) || t.Start > dailymodel.PlanDateStr(now) {
		return -1, ""
	}
	score := map[string]int{"Low": 1, "Normal": 3, "High": 7, "Urgent": 12}[t.Priority]
	score += map[string]int{"Normal": 1, "High": 2, "Urgent": 4}[p.Priority]
	why := []string{t.Priority + " priority"}
	if t.Stage == "Doing" {
		score += 3
		why = append(why, "in progress")
	}
	if d, e := time.Parse(time.DateOnly, t.Due); e == nil && d.Before(now.AddDate(0, 0, 7)) {
		score += 10
		why = append(why, "due "+t.Due)
	}
	count := 0
	for _, q := range p.Tasks {
		if q.Dependency == t.ID && q.Stage != "Done" {
			count++
		}
	}
	if count > 0 {
		score += count * 5
		why = append(why, fmt.Sprintf("unblocks %d", count))
	}
	remaining := max(0, t.Minutes-t.Logged)
	if t.Minutes > 0 && remaining > window {
		score -= 3
		why = append(why, fmt.Sprintf("%d min left · start with %d", remaining, window))
	}
	if remaining > 0 && remaining <= window {
		score += 7
		why = append(why, fmt.Sprintf("fits %d min", window))
	}
	return score, strings.Join(why, " · ")
}
