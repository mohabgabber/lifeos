package records

import (
	"encoding/json"
	"fmt"
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

type LifeMeasures struct {
	Timed                                                                                  map[string]dailymodel.LifeMeasure
	Study, Reading, Recall, Reviewed, Learned, Tasks, Milestones, Focus, Distance, Savings dailymodel.LifeMeasure
}

func (m *LifeMeasures) Init() {
	m.Timed = map[string]dailymodel.LifeMeasure{}
	m.Study = dailymodel.LifeMeasure{}
	m.Reading = dailymodel.LifeMeasure{}
	m.Recall = dailymodel.LifeMeasure{}
	m.Reviewed = dailymodel.LifeMeasure{}
	m.Learned = dailymodel.LifeMeasure{}
	m.Tasks = dailymodel.LifeMeasure{}
	m.Milestones = dailymodel.LifeMeasure{}
	m.Focus = dailymodel.LifeMeasure{}
	m.Distance = dailymodel.LifeMeasure{}
	m.Savings = dailymodel.LifeMeasure{}
}

func (m *LifeMeasures) Reviews(events []academymodel.ReviewEvent, loc *time.Location, after, until string, visit func(academymodel.ReviewEvent, time.Time)) {
	undone := map[string]bool{}
	for _, v := range events {
		if v.Undo != "" {
			undone[v.Undo] = true
		}
	}
	seen := map[string]bool{}
	learned := map[string]bool{}
	slices.SortStableFunc(events, func(x, y academymodel.ReviewEvent) int { return strings.Compare(x.Day, y.Day) })
	for _, v := range events {
		if undone[v.ID] || seen[v.ID] || !slices.Contains([]string{"Again", "Hard", "Good", "Easy"}, v.Grade) {
			continue
		}
		seen[v.ID] = true
		d := v.Day
		if len(d) != 10 || d > until {
			continue
		}
		success := v.Grade != "Again"
		if d >= after {
			m.Reviewed[d]++
			if success {
				m.Recall[d]++
				if !learned[v.Card] {
					m.Learned[d]++
				}
			} else {
				m.Recall[d] += 0
			}
			if visit != nil {
				when := time.UnixMilli(v.At).In(loc)
				if dailymodel.LifeKey(when) != d {
					when, _ = time.ParseInLocation(time.DateOnly, d, loc)
				}
				visit(v, when)
			}
		}
		if success {
			learned[v.Card] = true
		}
	}
}

// Group in database order. Undo and duplicate IDs are course-local, so the
// retained memory footprint is one deck even for a very large Academy library.
func LifeReviewLogs(a platform.AppRequest, visit func(string, []academymodel.ReviewEvent)) error {
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+` AND i.owner=$2 AND i.kind='reviews' AND i.audience='private'
 AND EXISTS(SELECT 1 FROM lifeos_item c JOIN members cm ON cm.id=c.owner AND cm.active WHERE c.id=i.parent AND c.app=i.app AND c.kind='course' AND (c.owner=$2 OR c.audience='household'))
 ORDER BY i.parent,i.created,i.id`, a.App, a.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	var events []academymodel.ReviewEvent
	parent := ""
	for rows.Next() {
		x, err := a.ReadItem(rows)
		if err != nil {
			return err
		}
		if parent != "" && parent != x.Parent {
			visit(parent, events)
			events = nil
		}
		parent = x.Parent
		var batch []academymodel.ReviewEvent
		if err = json.Unmarshal(x.Data, &batch); err != nil {
			return err
		}
		events = append(events, batch...)
	}
	if parent != "" {
		visit(parent, events)
	}
	return rows.Err()
}

func (m LifeMeasures) ExtraTeam(l dailymodel.LifeLog, today string) float64 {
	source := map[string]dailymodel.LifeMeasure{"study": m.Study}[l.Team]
	if l.Joined == "" || source == nil {
		return 0
	}
	return source.Sum(max(l.Joined, today[:7]+"-01"), today)
}

func (m LifeMeasures) Recap(l dailymodel.LifeLog, today string) *dailymodel.LifePanel {
	p := dailymodel.Panel("Weekly highlights", "Seven days ending "+today+" compared with the previous seven. A dash means there were no available records.")
	start := dailymodel.LifeShift(today, -6)
	before, prior := dailymodel.LifeShift(today, -13), dailymodel.LifeShift(today, -7)
	rows := []struct {
		title, unit string
		v           dailymodel.LifeMeasure
	}{
		{"Timed work", " min", m.Timed["clock-work"]}, {"Timed learning", " min", m.Timed["clock-learning"]}, {"Timed travel", " min", m.Timed["clock-travel"]}, {"Timed exercise", " min", m.Timed["clock-exercise"]},
		{"Walking distance", " km", m.Distance}, {"Focus sessions", "", m.Focus}, {"Study sessions", "", m.Study}, {"Reading", " min", m.Reading}, {"Successful recalls", "", m.Recall}, {"Newly recalled cards", "", m.Learned}, {"Project tasks", "", m.Tasks}, {"Milestones", "", m.Milestones},
	}
	for _, metric := range rows {
		v := metric.v.Days(today, 14)
		if slices.Max(v) < 0 {
			continue
		}
		name := func(vals []float64, total float64) string {
			if slices.Max(vals) < 0 {
				return "—"
			}
			return dailymodel.LifeNum(total) + metric.unit
		}
		p.Row(metric.title+" · "+name(v[7:], metric.v.Sum(start, today)), "Previous week · "+name(v[:7], metric.v.Sum(before, prior)), platform.Fields{"bars": v})
	}
	current, _, active, streak, _, _ := dailymodel.LifeSummary(l, today)
	old, _, _, _, _, _ := dailymodel.LifeSummary(l, prior)
	p.Row(fmt.Sprintf("Level %d · %d active days", current/500+1, active), fmt.Sprintf("Started at level %d · %d weeks in your streak", old/500+1, streak))
	beforeTotals := [6]int{}
	afterTotals := [6]int{}
	for key, d := range l.Days {
		if key <= today {
			for i, n := range d.Skills {
				afterTotals[i] += n
				if key < start {
					beforeTotals[i] += n
				}
			}
		}
	}
	earned := 0
	for i, n := range afterTotals {
		earned += n/100 - beforeTotals[i]/100
	}
	if earned > 0 {
		p.Row(fmt.Sprintf("%d skill milestones", earned), "See skill levels in Goals", dailymodel.LifeAction("goals", ""))
	}
	return p
}

func (m LifeMeasures) Records(now time.Time) *dailymodel.LifePanel {
	p := dailymodel.Panel("Personal bests", "Private to you. Daily records span 90 days. Weekly and monthly records use completed periods. Gaps indicate unavailable data.")
	today := dailymodel.LifeKey(now)
	add := func(label, unit, detail string, dates []string, values []float64, available []bool) {
		idx := -1
		for i, v := range values {
			if available[i] && (idx < 0 || v > values[idx]) {
				idx = i
			}
		}
		if idx < 0 {
			return
		}
		chart := slices.Clone(values)
		// Preserve the signed percentage in the label while the bar height
		// denotes distance above the lowest observed month.
		floor := 0.
		for i, v := range values {
			if available[i] {
				floor = min(floor, v)
			}
		}
		for i := range chart {
			if !available[i] {
				chart[i] = -1
			} else {
				chart[i] -= floor
			}
		}
		if floor < 0 {
			detail += " · chart starts at " + dailymodel.LifeNum(floor) + unit
		}
		p.Row(label+" · "+dailymodel.LifeNum(values[idx])+unit, dates[idx]+" · "+detail, platform.Fields{"bars": chart, "record": idx == len(values)-1})
	}
	for _, metric := range []struct {
		title, unit, detail string
		v                   dailymodel.LifeMeasure
	}{
		{"Walking", " km", "Includes step estimates", m.Distance}, {"Focus sessions", "", "Most in a day", m.Focus}, {"Successful recall", "", "Good, Easy or Hard grades after undo", m.Recall}, {"Milestones", "", "Project milestones completed", m.Milestones},
	} {
		values := metric.v.Days(today, 90)
		dates := []string{}
		available := []bool{}
		for i, n := range values {
			dates = append(dates, dailymodel.LifeShift(today, i-89))
			available = append(available, n >= 0)
		}
		add(metric.title, metric.unit, metric.detail, dates, values, available)
	}
	for _, metric := range []struct {
		title, unit, detail string
		v                   dailymodel.LifeMeasure
		weekly              bool
	}{
		{"Productive week", "", "Focus sessions · week starting", m.Focus, true},
		{"Monthly reading", " min", "Recorded reading and listening time", m.Reading, false},
		{"Monthly savings rate", "%", "Income less expenses · current conversion rates", m.Savings, false},
	} {
		values := []float64{}
		dates := []string{}
		available := []bool{}
		first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		for i := 12; i >= 1; i-- {
			d := first.AddDate(0, -i, 0)
			key := d.Format("2006-01")
			last := dailymodel.LifeKey(d.AddDate(0, 1, -1))
			if metric.weekly {
				key = dailymodel.LifeShift(dailymodel.LifeWeek(today), -7*i)
				last = dailymodel.LifeShift(key, 6)
			}
			total := 0.
			ok := false
			for at, v := range metric.v {
				if at >= key && at <= last {
					total += v
					ok = true
				}
			}
			dates = append(dates, key)
			values = append(values, total)
			available = append(available, ok)
		}
		add(metric.title, metric.unit, metric.detail, dates, values, available)
	}
	if len(p.Rows) == 0 {
		p.Row("No recorded bests yet", "Use an available app to start a history.")
	}
	return p
}

func LifeStudyMoments(a platform.AppRequest, h *lifeHistory, p *dailymodel.LifePanel, links map[string]dailymodel.LifeStudyLink) error {
	day := h.day
	if e := dailymodel.LifeStudyIndex(a, "course", links); e != nil {
		return e
	}
	date := dailymodel.LifeKey(day)
	var metrics LifeMeasures
	metrics.Init()
	return LifeReviewLogs(a, func(course string, events []academymodel.ReviewEvent) {
		count, recall := 0, 0
		var at time.Time
		metrics.Reviews(events, day.Location(), "1900-01-01", h.Today, func(v academymodel.ReviewEvent, t time.Time) {
			h.Tally("reviews", v.Day, 1)
			if v.Grade != "Again" {
				h.Tally("recall", v.Day, 1)
			}
			if v.Day != date {
				return
			}
			if count == 0 || t.Before(at) {
				at = t
			}
			count++
			if v.Grade != "Again" {
				recall++
			}
		})
		if count > 0 {
			p.Row(fmt.Sprintf("%d flashcards reviewed", count), fmt.Sprintf("%s · %d successful recalls", at.Format("15:04"), recall), platform.Fields{"app": "learning", "id": course, "kind": "flashcards", "at": at.UnixMilli()})
		}
	})
}
