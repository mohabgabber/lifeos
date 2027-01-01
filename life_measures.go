package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Only the requesting session sees these aggregates. Never copy a review,
// activity log, account or per-person scores into someone's progress record.
type lifeMeasure map[string]float64
type lifeMeasures struct {
	Timed                                                                                  map[string]lifeMeasure
	Study, Reading, Recall, Reviewed, Learned, Tasks, Milestones, Focus, Distance, Savings lifeMeasure
}

func (m *lifeMeasures) init() {
	m.Timed = map[string]lifeMeasure{}
	m.Study = lifeMeasure{}
	m.Reading = lifeMeasure{}
	m.Recall = lifeMeasure{}
	m.Reviewed = lifeMeasure{}
	m.Learned = lifeMeasure{}
	m.Tasks = lifeMeasure{}
	m.Milestones = lifeMeasure{}
	m.Focus = lifeMeasure{}
	m.Distance = lifeMeasure{}
	m.Savings = lifeMeasure{}
}
func (m lifeMeasure) sum(start, end string) float64 {
	var n float64
	for k, v := range m {
		if k >= start && k <= end {
			n += v
		}
	}
	return n
}
func (m lifeMeasure) days(today string, n int) []float64 {
	v := make([]float64, n)
	for i := range v {
		v[i] = -1
		if x, ok := m[lifeShift(today, i-n+1)]; ok {
			v[i] = x
		}
	}
	return v
}
func (m *lifeMeasures) reviews(events []reviewEvent, loc *time.Location, after, until string, visit func(reviewEvent, time.Time)) {
	undone := map[string]bool{}
	for _, v := range events {
		if v.Undo != "" {
			undone[v.Undo] = true
		}
	}
	seen := map[string]bool{}
	learned := map[string]bool{}
	slices.SortStableFunc(events, func(x, y reviewEvent) int { return strings.Compare(x.Day, y.Day) })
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
				if lifeKey(when) != d {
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
func lifeReviewLogs(a appRequest, visit func(string, []reviewEvent)) error {
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+` AND i.owner=$2 AND i.kind='reviews' AND i.audience='private'
 AND EXISTS(SELECT 1 FROM lifeos_item c JOIN members cm ON cm.id=c.owner AND cm.active WHERE c.id=i.parent AND c.app=i.app AND c.kind='course' AND (c.owner=$2 OR c.audience='household'))
 ORDER BY i.parent,i.created,i.id`, a.App, a.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	var events []reviewEvent
	parent := ""
	for rows.Next() {
		x, err := a.readItem(rows)
		if err != nil {
			return err
		}
		if parent != "" && parent != x.Parent {
			visit(parent, events)
			events = nil
		}
		parent = x.Parent
		var batch []reviewEvent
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
func lifeFinanceVisible(a appRequest) (bool, error) {
	if a.Restricted {
		return false, nil
	}
	lock, e := financeLock(a.ctx, a.tx, a.ID, a.Session)
	if e != nil || lock.Enabled {
		return false, e
	}
	var enabled bool
	e = a.tx.QueryRowContext(a.ctx, "SELECT NOT EXISTS(SELECT FROM lifeos_access WHERE member=$1 AND NOT finance_enabled)", a.ID).Scan(&enabled)
	return enabled, e
}
func lifeSavings(a appRequest, now time.Time) (lifeMeasure, error) {
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	var base string
	var raw []byte
	if e := a.tx.QueryRowContext(a.ctx, "SELECT currency,quotes||overrides FROM household").Scan(&base, &raw); e != nil {
		return nil, e
	}
	rates := map[string]string{}
	if e := json.Unmarshal(raw, &rates); e != nil {
		return nil, e
	}
	if rates == nil {
		rates = map[string]string{}
	}
	rates[base] = "1"
	rows, e := a.tx.QueryContext(a.ctx, `SELECT body->>'date',body->>'kind',body->>'amount',body->>'currency' FROM entries WHERE owner=$1 AND body->>'date'>=$2 AND body->>'date'<$3 AND body->>'kind' IN ('expense','income')`, a.ID, lifeKey(first.AddDate(0, -12, 0)), lifeKey(first))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	income := map[string]decimal.Decimal{}
	spent := map[string]decimal.Decimal{}
	badRate := map[string]bool{}
	for rows.Next() {
		var date, kind, amount, unit string
		if err := rows.Scan(&date, &kind, &amount, &unit); err != nil {
			return nil, err
		}
		if len(date) != 10 {
			continue
		}
		key := date[:7]
		fx, err := decimal.NewFromString(rates[unit])
		n, valid := decimal.NewFromString(amount)
		if err != nil || valid != nil || !fx.IsPositive() {
			badRate[key] = true
			continue
		}
		if kind == "income" {
			income[key] = income[key].Add(n.Mul(fx))
		} else {
			spent[key] = spent[key].Add(n.Mul(fx))
		}
	}
	result := lifeMeasure{}
	for k, n := range income {
		if !badRate[k] && n.IsPositive() {
			result[k] = n.Sub(spent[k]).Mul(decimal.NewFromInt(100)).Div(n).InexactFloat64()
		}
	}
	return result, rows.Err()
}

func (s *server) lifeMeasurements(a appRequest, l lifeLog, now time.Time, scope string) (lifeMeasures, error) {
	var m lifeMeasures
	m.init()
	loc := now.Location()
	today := lifeKey(now)
	after := lifeShift(today, -89)
	// Only query the relevant source when refreshing an opted-in goal.
	all := scope == "profile" || scope == "recap"
	okFor := func(app string) (appRequest, bool, error) {
		if app == a.App {
			return a, true, nil
		}
		if slices.Contains(l.Hidden, app) {
			return appRequest{}, false, nil
		}
		b, ok, e := s.wellbeingSource(a, app, true)
		return b, ok && !b.Restricted, e
	}
	if all {
		for _, app := range []string{"health", "daily"} {
			b, ok, e := okFor(app)
			if e != nil {
				return m, e
			}
			if !ok {
				continue
			}
			current := l
			if b.App != a.App {
				current = lifeLog{}
				if e = lifePrivate(b, "life-progress", func(x appItem) error { return json.Unmarshal(x.Data, &current) }); e != nil {
					return m, e
				}
			}
			for d, v := range current.Days {
				if d > today {
					continue
				}
				if app == "daily" && v.Sessions > 0 {
					m.Focus[d] = float64(v.Sessions)
				}
				if app == "health" && v.KM > 0 {
					m.Distance[d] = v.KM
				}
			}
		}
		if !slices.Contains(l.Hidden, "daily") {
			if _, ok, e := okFor("daily"); e != nil {
				return m, e
			} else if ok {
				if b, ok, e := okFor("mind"); e != nil {
					return m, e
				} else if ok {
					clock, err := wellbeingFocus(b)
					if err != nil {
						return m, err
					}
					clock.eachTrackedSegment(now.UnixMilli(), func(row timeSegment) {
						k := clockCategory(row)
						if k == "" {
							return
						}
						if m.Timed[k] == nil {
							m.Timed[k] = lifeMeasure{}
						}
						row.clockMinutes(loc, func(day string, minutes float64) { m.Timed[k][day] += minutes })
					})
				}
			}
		}
		if b, ok, e := okFor("projects"); e != nil {
			return m, e
		} else if ok {
			e = lifeProjectHistory(b, func(_ appItem, task projectTask) error {
				day := task.Completed[:10]
				if t, err := time.Parse(time.RFC3339, task.Completed); err == nil {
					day = lifeKey(t.In(loc))
				}
				if day <= today {
					m.Tasks[day]++
					if task.Kind == "Milestone" {
						m.Milestones[day]++
					}
				}
				return nil
			})
			if e != nil {
				return m, e
			}
		}
	}
	if all || scope == "study" {
		academy, allow, e := okFor("learning")
		if e != nil {
			return m, e
		}
		if allow {
			if all || scope == "study" {
				if b, ok, e := okFor("daily"); e != nil {
					return m, e
				} else if ok {
					if e = lifeHistoryItems(b, []string{"work"}, func(x appItem) error {
						var v dailyRecord
						if err := json.Unmarshal(x.Data, &v); err != nil {
							return err
						}
						if v.Source != "Academy" || v.End <= v.Start || !v.Done || v.Value <= 0 {
							return nil
						}
						day := lifeKey(time.UnixMilli(v.Start).In(loc))
						if day > today {
							return nil
						}
						if v.Category == "Reading" {
							return nil
						}
						m.Study[day]++
						return nil
					}); e != nil {
						return m, e
					}
				}
			}
			if all {
				if e = lifeReviewLogs(academy, func(_ string, events []reviewEvent) { m.reviews(events, loc, after, today, nil) }); e != nil {
					return m, e
				}
			}
		}
	}
	if scope == "profile" && !slices.Contains(l.Hidden, "finance") {
		if ok, e := lifeFinanceVisible(a); e != nil {
			return m, e
		} else if ok {
			m.Savings, e = lifeSavings(a, now)
			if e != nil {
				return m, e
			}
		}
	}
	return m, nil
}

func (m lifeMeasures) extraTeam(l lifeLog, today string) float64 {
	source := map[string]lifeMeasure{"study": m.Study}[l.Team]
	if l.Joined == "" || source == nil {
		return 0
	}
	return source.sum(max(l.Joined, today[:7]+"-01"), today)
}
func (m lifeMeasures) recap(l lifeLog, today string) *lifePanel {
	p := panel("Weekly highlights", "Seven days ending "+today+" compared with the previous seven. A dash means there were no available records.")
	start := lifeShift(today, -6)
	before, prior := lifeShift(today, -13), lifeShift(today, -7)
	rows := []struct {
		title, unit string
		v           lifeMeasure
	}{
		{"Timed work", " min", m.Timed["clock-work"]}, {"Timed learning", " min", m.Timed["clock-learning"]}, {"Timed travel", " min", m.Timed["clock-travel"]}, {"Timed exercise", " min", m.Timed["clock-exercise"]},
		{"Walking distance", " km", m.Distance}, {"Focus sessions", "", m.Focus}, {"Study sessions", "", m.Study}, {"Reading", " min", m.Reading}, {"Successful recalls", "", m.Recall}, {"Newly recalled cards", "", m.Learned}, {"Project tasks", "", m.Tasks}, {"Milestones", "", m.Milestones},
	}
	for _, metric := range rows {
		v := metric.v.days(today, 14)
		if slices.Max(v) < 0 {
			continue
		}
		name := func(vals []float64, total float64) string {
			if slices.Max(vals) < 0 {
				return "—"
			}
			return lifeNum(total) + metric.unit
		}
		p.row(metric.title+" · "+name(v[7:], metric.v.sum(start, today)), "Previous week · "+name(v[:7], metric.v.sum(before, prior)), fields{"bars": v})
	}
	current, _, active, streak, _, _ := lifeSummary(l, today)
	old, _, _, _, _, _ := lifeSummary(l, prior)
	p.row(fmt.Sprintf("Level %d · %d active days", current/500+1, active), fmt.Sprintf("Started at level %d · %d weeks in your streak", old/500+1, streak))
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
		p.row(fmt.Sprintf("%d skill milestones", earned), "See skill levels in Goals", lifeAction("goals", ""))
	}
	return p
}

func (m lifeMeasures) records(now time.Time) *lifePanel {
	p := panel("Personal bests", "Private to you. Daily records span 90 days. Weekly and monthly records use completed periods. Gaps indicate unavailable data.")
	today := lifeKey(now)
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
			detail += " · chart starts at " + lifeNum(floor) + unit
		}
		p.row(label+" · "+lifeNum(values[idx])+unit, dates[idx]+" · "+detail, fields{"bars": chart, "record": idx == len(values)-1})
	}
	for _, metric := range []struct {
		title, unit, detail string
		v                   lifeMeasure
	}{
		{"Walking", " km", "Includes step estimates", m.Distance}, {"Focus sessions", "", "Most in a day", m.Focus}, {"Successful recall", "", "Good, Easy or Hard grades after undo", m.Recall}, {"Milestones", "", "Project milestones completed", m.Milestones},
	} {
		values := metric.v.days(today, 90)
		dates := []string{}
		available := []bool{}
		for i, n := range values {
			dates = append(dates, lifeShift(today, i-89))
			available = append(available, n >= 0)
		}
		add(metric.title, metric.unit, metric.detail, dates, values, available)
	}
	for _, metric := range []struct {
		title, unit, detail string
		v                   lifeMeasure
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
			last := lifeKey(d.AddDate(0, 1, -1))
			if metric.weekly {
				key = lifeShift(lifeWeek(today), -7*i)
				last = lifeShift(key, 6)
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
		p.row("No recorded bests yet", "Use an available app to start a history.")
	}
	return p
}

type lifeStudyLink struct{ name, id, app, kind string }

func lifeStudyIndex(a appRequest, kind string, links map[string]lifeStudyLink) error {
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.kind=$3 AND (i.owner=$2 OR i.audience='household')", a.App, a.ID, kind)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.readItem(rows)
		if err != nil {
			return err
		}
		var title struct{ Title string }
		if e = json.Unmarshal(x.Data, &title); e != nil {
			return e
		}
		proof, err := appProof("daily", a.ID, "study-link", a.App+"/"+x.ID)
		if err != nil {
			return err
		}
		links["ref:"+proof] = lifeStudyLink{title.Title, x.ID, a.App, kind}
		key := "Academy · " + title.Title
		if _, exists := links[key]; exists {
			links[key] = lifeStudyLink{}
			continue
		}
		links[key] = lifeStudyLink{title.Title, x.ID, a.App, kind}
	}
	return rows.Err()
}
func lifeStudyMoments(a appRequest, h *lifeHistory, p *lifePanel, links map[string]lifeStudyLink) error {
	day := h.day
	if e := lifeStudyIndex(a, "course", links); e != nil {
		return e
	}
	date := lifeKey(day)
	var metrics lifeMeasures
	metrics.init()
	return lifeReviewLogs(a, func(course string, events []reviewEvent) {
		count, recall := 0, 0
		var at time.Time
		metrics.reviews(events, day.Location(), "1900-01-01", h.today, func(v reviewEvent, t time.Time) {
			h.tally("reviews", v.Day, 1)
			if v.Grade != "Again" {
				h.tally("recall", v.Day, 1)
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
			p.row(fmt.Sprintf("%d flashcards reviewed", count), fmt.Sprintf("%s · %d successful recalls", at.Format("15:04"), recall), fields{"app": "learning", "id": course, "kind": "flashcards", "at": at.UnixMilli()})
		}
	})
}

func clockCategory(v timeSegment) string {
	if v.Break {
		return "clock-break"
	}
	switch v.Activity {
	case "":
		return ""
	case "Work", "Learning", "Exercise", "Travel":
		return "clock-" + strings.ToLower(v.Activity)
	case "Break":
		return "clock-break"
	default:
		return "clock-other"
	}
}
