package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func wellbeingClient(r *http.Request) string {
	switch r.Header.Get("X-Client") {
	case "android":
		return "Android"
	case "windows":
		return "Windows"
	}
	return "Web"
}
func wellbeingZone(s *server, name string) (*time.Location, error) {
	if name == "" {
		if s.zone == nil {
			return time.UTC, nil
		}
		return s.zone, nil
	}
	z, e := time.LoadLocation(name)
	if e != nil || name == "Local" {
		return nil, bad("Check your time zone")
	}
	return z, nil
}
func (s *server) wellbeingSource(a appRequest, name string, widget bool) (appRequest, bool, error) {
	g, e := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: name})
	return appRequest{a.ctx, a.tx, g}, e == nil && g.check() == nil && (!widget || !g.Protected), e
}
func wellbeingFocus(a appRequest) (focusState, error) {
	// Home and Health may visit the timer and health goals in opposite
	// orders. This snapshot advances only an in-memory copy of the timer.
	item, e := a.personalSnapshot("timer", "focus")
	if e != nil {
		return focusState{}, e
	}
	t := defaultFocus()
	if item.Version > 0 {
		if e = json.Unmarshal(item.Data, &t); e != nil {
			return t, e
		}
	}
	t.advance(time.Now().UnixMilli(), false)
	return t, nil
}
func wellbeingCalendar(a appRequest, kinds []string, feeds bool) ([]appItem, []dailyRecord, error) {
	var all []appItem
	var records []dailyRecord
	cursor := ""
	for {
		items, next, e := a.itemPage(kinds, cursor, 400)
		if e != nil {
			return nil, nil, e
		}
		for _, x := range items {
			if !x.Owned && (x.Kind != "event" || x.Audience != "household") {
				continue
			}
			var d dailyRecord
			if e = json.Unmarshal(x.Data, &d); e != nil {
				return nil, nil, e
			}
			records = append(records, d)
			all = append(all, x)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if feeds {
		if e := appendSubscriptions(a, fields{}, &all, &records); e != nil {
			return nil, nil, e
		}
	}
	return all, records, nil
}

var scheduleKinds = strings.Fields("task event appointment shift block plan routine")

func (s *server) wellbeingContinuation(a appRequest, r *http.Request) (any, error) {
	var in struct {
		Zone string `json:"zone"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if a.Protected {
		return fields{}, nil
	}
	loc, err := wellbeingZone(s, in.Zone)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(loc)
	if a.App == "health" {
		x, e := a.personal("planner", "health")
		if e != nil {
			return nil, e
		}
		var p healthPlanner
		if x.Version == 0 {
			return fields{}, nil
		}
		if e = json.Unmarshal(x.Data, &p); e != nil {
			return nil, e
		}
		w := p.Workout
		if w == nil {
			return fields{}, nil
		}
		last := ""
		if len(w.Sets) > 0 {
			last = w.Sets[len(w.Sets)-1].Exercise
		}
		return fields{"workout": fields{"id": w.ID, "name": w.Name, "started": w.Started, "rest": w.Rest, "sets": len(w.Sets), "exercise": last, "device": w.Device}}, nil
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	_, records, e := wellbeingCalendar(a, scheduleKinds, true)
	if e != nil {
		return nil, e
	}
	agenda := []fields{}
	for _, v := range records {
		start, end, ok := dailyOccurs(v, day)
		if !ok || v.Done || end < now.UnixMilli() {
			continue
		}
		agenda = append(agenda, fields{"title": v.Title, "start": start, "end": end})
	}
	slices.SortFunc(agenda, func(x, y fields) int { return cmp.Compare(x["start"].(int64), y["start"].(int64)) })
	out := fields{"today": agenda[:min(len(agenda), 6)]}
	if m, ok, e := s.wellbeingSource(a, "mind", true); e != nil {
		return nil, e
	} else if ok {
		t, e := wellbeingFocus(m)
		if e != nil {
			return nil, e
		}
		if t.active() {
			out["focus"] = fields{"label": t.Plan.Label, "phase": t.Phase, "end": t.End, "pausedAt": t.PausedAt, "session": t.Session, "device": t.Device}
		}
		if e = m.check(); e != nil {
			return nil, e
		}
	}
	return out, nil
}

func sensorWindows(records []dailyRecord, entries []healthRow, date time.Time, days []healthDay) []fields {
	start, end := date.UnixMilli(), date.AddDate(0, 0, 1).UnixMilli()
	sessions := []fields{}
	for _, v := range records {
		if v.End <= v.Start || v.End <= start || v.End > end || (v.Kind != "sleep" && v.Kind != "activity") {
			continue
		}
		values := []string{}
		for _, key := range []string{"Overnight bpm", "Overnight breaths/min", "Interruptions", "Average bpm", "Peak bpm", "Active kcal", "km", "Recovery bpm"} {
			if n, ok := v.Values[key]; ok {
				if key == "Recovery bpm" {
					values = append(values, fmt.Sprintf("Pulse drop after 1 min · %+.0f bpm", n))
				} else {
					values = append(values, fmt.Sprintf("%s · %.1f", key, n))
				}
			}
		}
		count := 0.0
		for k, n := range v.Values {
			if strings.HasPrefix(k, "BPM ") {
				count += n
			}
		}
		for i := 0; i <= 300 && count > 0; i += 20 {
			if n := v.Values[fmt.Sprintf("BPM %d", i)]; n > 0 {
				values = append(values, fmt.Sprintf("%d–%d bpm · %.0f%% of samples", i, i+19, n*100/count))
			}
		}
		title := v.Title
		sets := 0
		if v.Kind == "activity" {
			longest := int64(0)
			for _, x := range entries {
				e := x.Entry
				if e.Type != "workout" || e.End.UnixMilli() <= e.At.UnixMilli() {
					continue
				}
				overlap := min(e.End.UnixMilli(), v.End) - max(e.At.UnixMilli(), v.Start)
				if overlap > longest && 2*overlap >= max(e.End.UnixMilli()-e.At.UnixMilli(), v.End-v.Start) {
					longest = overlap
					title = e.Name + " · matched by time"
					sets = len(e.Sets)
				}
			}
		}
		sessions = append(sessions, fields{"name": title, "at": v.Start, "end": v.End, "sets": sets, "metrics": values})
	}
	for _, v := range records {
		if v.Kind != "sleep" || v.End <= v.Start {
			continue
		}
		date := time.UnixMilli(v.End - 1).In(date.Location()).Format(time.DateOnly)
		for _, d := range days {
			if d.Day == date {
				for _, key := range []string{"Overnight bpm", "Overnight breaths/min", "Interruptions"} {
					if n, ok := v.Values[key]; ok {
						d.Values[key] = n
					}
				}
			}
		}
	}
	slices.SortFunc(sessions, func(x, y fields) int { return cmp.Compare(x["at"].(int64), y["at"].(int64)) })
	return sessions
}

func addCommuteMetrics(days []healthDay, records []dailyRecord, zone *time.Location) {
	points := map[string]map[string]float64{}
	for _, d := range days {
		points[d.Day] = d.Values
	}
	var visits []dailyRecord
	for _, r := range records {
		if r.Kind == "place" {
			visits = append(visits, r)
		}
	}
	slices.SortFunc(visits, func(a, b dailyRecord) int { return cmp.Compare(a.Start, b.Start) })
	for i, v := range visits {
		d := points[time.UnixMilli(v.Start).In(zone).Format(time.DateOnly)]
		if d == nil {
			continue
		}
		if strings.Contains(strings.ToLower(v.Title), "gym") {
			d["gym minutes"] += float64(v.End-v.Start) / 60000
		}
		if i > 0 && visits[i-1].Title != v.Title {
			gap := v.Start - visits[i-1].End
			if gap >= 60000 && gap <= 120*60000 {
				d["travel gap min"] += float64(gap) / 60000
			}
		}
	}
}

type dayProposal struct {
	Title    string `json:"title"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Why      string `json:"why"`
	Category string `json:"category"`
	Key      string `json:"key"`
}
type slotObstruction struct{ start, end int64 }
type dayChoice struct {
	Day     string   `json:"day"`
	Zone    string   `json:"zone"`
	From    int      `json:"from"`
	To      int      `json:"to"`
	Buffer  int      `json:"buffer"`
	Workout int      `json:"workout"`
	Minutes int      `json:"minutes"`
	Apply   []string `json:"apply"`
}

func allocateBlocks(at time.Time, now time.Time, input dayChoice, items []appItem, records []dailyRecord, mode string) ([]dayProposal, []string) {
	type task struct {
		title, reason, category string
		minutes                 int
		due                     int64
		rank                    int
	}
	proposals, issues := []dayProposal{}, []string{}
	var busy []slotObstruction
	var estimated []float64
	var tasks []task
	day := at.UnixMilli()
	until := at.AddDate(0, 0, 1).UnixMilli()
	scheduled := map[string]bool{}
	for _, v := range records {
		if v.Kind == "work" && v.End > v.Start && v.Start > day-35*routeDay && v.End < day && v.End-v.Start < 180*60000 {
			estimated = append(estimated, float64(v.End-v.Start)/60000)
		}
		if v.Kind == "block" && v.Start >= day && v.Start < until {
			scheduled[v.Title] = true
		}
	}
	minutes := input.Minutes
	reason := "Your selected focus length"
	if minutes == 0 {
		if len(estimated) >= 5 {
			minutes = max(10, min(90, int(math.Round(observedMedian(estimated)))))
			reason = fmt.Sprintf("Typical duration from %d recorded work sessions", len(estimated))
		} else {
			minutes = 25
			reason = "Starter block while recording your work rhythm"
		}
	}
	if slices.Contains([]string{"Recovery", "Travel", "Vacation", "Ramadan"}, mode) {
		minutes = min(minutes, 20)
		reason += " · shorter blocks for " + mode
	}
	for i, v := range records {
		if v.Done {
			continue
		}
		if v.Kind == "task" && items[i].Owned {
			if scheduled[v.Title] {
				continue
			}
			rank := 0
			if strings.EqualFold(v.Priority, "High") {
				rank++
			}
			if v.Start > 0 && v.Start < until {
				rank += 2
			}
			tasks = append(tasks, task{v.Title, reason, "Work", minutes, v.Start, rank})
			continue
		}
		if !slices.Contains(scheduleKinds, v.Kind) {
			continue
		}
		start, end, ok := dailyOccurs(v, at)
		if ok && end > start {
			busy = append(busy, slotObstruction{start - int64(max(input.Buffer, v.Before))*60000, end + int64(max(input.Buffer, v.After))*60000})
		}
	}
	if input.Workout > 0 && !scheduled["Workout"] {
		tasks = append(tasks, task{"Workout", "Requested workout including your travel buffer", "Exercise", input.Workout, 0, 1})
	}
	if len(tasks) == 0 && !scheduled["Focus"] {
		tasks = append(tasks, task{"Focus", reason, "Work", minutes, 0, 0})
	}
	slices.SortStableFunc(tasks, func(x, y task) int {
		if x.rank != y.rank {
			return cmp.Compare(y.rank, x.rank)
		}
		if x.due == 0 && y.due > 0 {
			return 1
		}
		if y.due == 0 && x.due > 0 {
			return -1
		}
		return cmp.Compare(x.due, y.due)
	})
	slices.SortFunc(busy, func(x, y slotObstruction) int { return cmp.Compare(x.start, y.start) })
	clashes := 0
	for i := 1; i < len(busy); i++ {
		if busy[i].start < busy[i-1].end {
			clashes++
		}
	}
	if clashes > 0 {
		issues = append(issues, fmt.Sprintf("%d overlaps in existing commitments or travel buffers.", clashes))
	}
	start := time.Date(at.Year(), at.Month(), at.Day(), input.From, 0, 0, 0, at.Location()).UnixMilli()
	limit := time.Date(at.Year(), at.Month(), at.Day(), input.To, 0, 0, 0, at.Location()).UnixMilli()
	start = max(start, ((now.UnixMilli()+899999)/900000)*900000)
	for _, t := range tasks {
		if len(proposals) >= 8 {
			break
		}
		candidate := start
		duration := int64(t.minutes) * 60000
		for _, b := range busy {
			if candidate+duration > b.start && candidate < b.end {
				candidate = b.end
			}
		}
		if candidate+duration > limit {
			if len(issues) < 4 {
				issues = append(issues, t.title+" needs a longer free window.")
			}
			continue
		}
		why := t.reason
		if t.due != 0 && candidate+duration > t.due {
			why += " · deadline already passed or at risk"
		}
		key := digest(fmt.Sprintf("%d/%d/%s/%s", candidate, duration, t.category, t.title))
		proposals = append(proposals, dayProposal{t.title, candidate, candidate + duration, why, t.category, key})
		start = candidate + duration + int64(input.Buffer)*60000
	}
	return proposals, issues
}
func (s *server) wellbeingAgenda(a appRequest, r *http.Request) (any, error) {
	var in dayChoice
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.From < 0 || in.To < 1 || in.From >= in.To || in.To > 24 || in.Buffer < 0 || in.Buffer > 180 || in.Minutes < 0 || in.Minutes > 180 || in.Workout < 0 || in.Workout > 240 || len(in.Apply) > 8 {
		return nil, bad("Check work hours and durations")
	}
	z, e := wellbeingZone(s, in.Zone)
	if e != nil {
		return nil, e
	}
	day, e := time.ParseInLocation(time.DateOnly, in.Day, z)
	if e != nil || day.Before(time.Now().Add(-26*time.Hour)) || day.After(time.Now().Add(365*24*time.Hour)) {
		return nil, bad("Choose today or a date in the next year")
	}
	if _, e = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); e != nil {
		return nil, e
	}
	all, records, e := wellbeingCalendar(a, append(slices.Clone(scheduleKinds), "work"), true)
	if e != nil {
		return nil, e
	}
	_, p, e := getCoach(a)
	if e != nil {
		return nil, e
	}
	choices, issues := allocateBlocks(day, time.Now(), in, all, records, p["mode"])
	if len(in.Apply) == 0 {
		return fields{"choices": choices, "warnings": issues}, nil
	}
	count := 0
	for _, choice := range choices {
		if !slices.Contains(in.Apply, choice.Key) {
			continue
		}
		entry := dailyRecord{Kind: "block", Title: choice.Title, Start: choice.Start, End: choice.End, Zone: in.Zone, Source: "manual", Category: choice.Category}
		if e = dailyApply(a, dailyAccess{"daily": a}, dailyChange{Token: "agenda/" + choice.Key, Entry: entry}); e != nil {
			return nil, e
		}
		count++
	}
	if count != len(in.Apply) {
		return nil, problem{409, "The calendar changed. Review a fresh preview before adding any blocks."}
	}
	return fields{"added": count}, nil
}
func (s *server) wellbeingRecap(a appRequest, r *http.Request) (any, error) {
	var in struct {
		Zone   string `json:"zone"`
		Period string `json:"period"`
	}
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	loc, e := wellbeingZone(s, in.Zone)
	if e != nil {
		return nil, e
	}
	now := time.Now().In(loc)
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	end := from.AddDate(0, 1, 0)
	switch in.Period {
	case "Week":
		from = time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, 0, 0, 0, 0, loc)
		end = from.AddDate(0, 0, 7)
	case "Month":
	case "Last month":
		end = from
		from = from.AddDate(0, -1, 0)
	case "Year":
		from = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
		end = from.AddDate(1, 0, 0)
	case "Last year":
		end = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
		from = end.AddDate(-1, 0, 0)
	default:
		return nil, bad("Select a review period")
	}
	if end.After(now) {
		end = time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	}
	days := int(math.Round(end.Sub(from).Hours() / 24))
	date := end.AddDate(0, 0, -1)
	var totals []healthDay
	keys := []string{"work", "planned", "focus", "screen", "completed", "switches", "named places", "overtime"}
	if a.App == "health" {
		keys = []string{"sleep", "steps", "exercise", "kcal", "protein", "water", "heart", "HRV", "oxygen", "resting heart", "body fat", "weight", "sodium mg", "calcium mg", "potassium mg", "iron mg"}
		base, e := s.healthPeriod(a, healthInput{Day: date.Format(time.DateOnly), Days: days, Zone: loc.String()})
		if e != nil {
			return nil, e
		}
		totals = base.(fields)["days"].([]healthDay)
	} else {
		var t focusState
		if m, ok, e := s.wellbeingSource(a, "mind", false); e != nil {
			return nil, e
		} else if ok {
			t, e = wellbeingFocus(m)
			if e != nil {
				return nil, e
			}
			if e = m.check(); e != nil {
				return nil, e
			}
		}
		items, records, e := wellbeingCalendar(a, strings.Fields("preferences usage browser timeline work event appointment shift block plan task completion place budget classification"), true)
		if e != nil {
			return nil, e
		}
		report := dailyReport(date, days, records, nil, nil, t, nil, items)
		for _, d := range report["days"].([]dailyDay) {
			totals = append(totals, healthDay{Day: d.Day, Values: d.Values})
		}
	}
	result := []fields{}
	for _, key := range keys {
		var v []float64
		var total float64
		for _, day := range totals {
			if n, ok := day.Values[key]; ok {
				v = append(v, n)
				total += n
			}
		}
		if len(v) == 0 {
			continue
		}
		n := len(v)
		result = append(result, fields{"metric": key, "mean": math.Round(total*10/float64(n)) / 10, "total": math.Round(total*10) / 10, "observed": n, "best": slices.Max(v)})
	}
	return fields{"from": from.Format(time.DateOnly), "to": date.Format(time.DateOnly), "days": days, "metrics": result, "period": in.Period, "year": strconv.Itoa(date.Year())}, nil
}
