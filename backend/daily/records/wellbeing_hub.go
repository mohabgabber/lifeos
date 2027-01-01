package records

import (
	"cmp"
	"encoding/json"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func WellbeingCalendar(a platform.AppRequest, kinds []string, feeds bool) ([]platform.AppItem, []DailyRecord, error) {
	var all []platform.AppItem
	var records []DailyRecord
	cursor := ""
	for {
		items, next, e := a.ItemPage(kinds, cursor, 400)
		if e != nil {
			return nil, nil, e
		}
		for _, x := range items {
			if !x.Owned && (x.Kind != "event" || x.Audience != "household") {
				continue
			}
			var d DailyRecord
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
		if e := AppendSubscriptions(a, platform.Fields{}, &all, &records); e != nil {
			return nil, nil, e
		}
	}
	return all, records, nil
}

func WellbeingContinuation(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Zone string `json:"zone"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if a.Protected {
		return platform.Fields{}, nil
	}
	loc, err := dailymodel.WellbeingZone(s, in.Zone)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(loc)
	if a.App == "health" {
		x, e := a.Personal("planner", "health")
		if e != nil {
			return nil, e
		}
		var p healthmodel.HealthPlanner
		if x.Version == 0 {
			return platform.Fields{}, nil
		}
		if e = json.Unmarshal(x.Data, &p); e != nil {
			return nil, e
		}
		w := p.Workout
		if w == nil {
			return platform.Fields{}, nil
		}
		last := ""
		if len(w.Sets) > 0 {
			last = w.Sets[len(w.Sets)-1].Exercise
		}
		return platform.Fields{"workout": platform.Fields{"id": w.ID, "name": w.Name, "started": w.Started, "rest": w.Rest, "sets": len(w.Sets), "exercise": last, "device": w.Device}}, nil
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	_, records, e := WellbeingCalendar(a, dailymodel.ScheduleKinds, true)
	if e != nil {
		return nil, e
	}
	agenda := []platform.Fields{}
	for _, v := range records {
		start, end, ok := DailyOccurs(v, day)
		if !ok || v.Done || end < now.UnixMilli() {
			continue
		}
		agenda = append(agenda, platform.Fields{"title": v.Title, "start": start, "end": end})
	}
	slices.SortFunc(agenda, func(x, y platform.Fields) int { return cmp.Compare(x["start"].(int64), y["start"].(int64)) })
	out := platform.Fields{"today": agenda[:min(len(agenda), 6)]}
	if m, ok, e := dailymodel.WellbeingSource(s, a, "mind", true); e != nil {
		return nil, e
	} else if ok {
		t, e := dailymodel.WellbeingFocus(m)
		if e != nil {
			return nil, e
		}
		if t.Active() {
			out["focus"] = platform.Fields{"label": t.Plan.Label, "phase": t.Phase, "end": t.End, "pausedAt": t.PausedAt, "session": t.Session, "device": t.Device}
		}
		if e = m.Check(); e != nil {
			return nil, e
		}
	}
	return out, nil
}

func SensorWindows(records []DailyRecord, entries []healthmodel.HealthRow, date time.Time, days []healthmodel.HealthDay) []platform.Fields {
	start, end := date.UnixMilli(), date.AddDate(0, 0, 1).UnixMilli()
	sessions := []platform.Fields{}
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
		sessions = append(sessions, platform.Fields{"name": title, "at": v.Start, "end": v.End, "sets": sets, "metrics": values})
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
	slices.SortFunc(sessions, func(x, y platform.Fields) int { return cmp.Compare(x["at"].(int64), y["at"].(int64)) })
	return sessions
}

func addCommuteMetrics(days []healthmodel.HealthDay, records []DailyRecord, zone *time.Location) {
	points := map[string]map[string]float64{}
	for _, d := range days {
		points[d.Day] = d.Values
	}
	var visits []DailyRecord
	for _, r := range records {
		if r.Kind == "place" {
			visits = append(visits, r)
		}
	}
	slices.SortFunc(visits, func(a, b DailyRecord) int { return cmp.Compare(a.Start, b.Start) })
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

func AllocateBlocks(at time.Time, now time.Time, input dailymodel.DayChoice, items []platform.AppItem, records []DailyRecord, mode string) ([]dailymodel.DayProposal, []string) {
	type task struct {
		title, reason, category string
		minutes                 int
		due                     int64
		rank                    int
	}
	proposals, issues := []dailymodel.DayProposal{}, []string{}
	var busy []dailymodel.SlotObstruction
	var estimated []float64
	var tasks []task
	day := at.UnixMilli()
	until := at.AddDate(0, 0, 1).UnixMilli()
	scheduled := map[string]bool{}
	for _, v := range records {
		if v.Kind == "work" && v.End > v.Start && v.Start > day-35*dailymodel.RouteDay && v.End < day && v.End-v.Start < 180*60000 {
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
			minutes = max(10, min(90, int(math.Round(dailymodel.ObservedMedian(estimated)))))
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
		if !slices.Contains(dailymodel.ScheduleKinds, v.Kind) {
			continue
		}
		start, end, ok := DailyOccurs(v, at)
		if ok && end > start {
			busy = append(busy, dailymodel.SlotObstruction{Start: start - int64(max(input.Buffer, v.Before))*60000, End: end + int64(max(input.Buffer, v.After))*60000})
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
	slices.SortFunc(busy, func(x, y dailymodel.SlotObstruction) int { return cmp.Compare(x.Start, y.Start) })
	clashes := 0
	for i := 1; i < len(busy); i++ {
		if busy[i].Start < busy[i-1].End {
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
			if candidate+duration > b.Start && candidate < b.End {
				candidate = b.End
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
		key := platform.Digest(fmt.Sprintf("%d/%d/%s/%s", candidate, duration, t.category, t.title))
		proposals = append(proposals, dailymodel.DayProposal{Title: t.title, Start: candidate, End: candidate + duration, Why: why, Category: t.category, Key: key})
		start = candidate + duration + int64(input.Buffer)*60000
	}
	return proposals, issues
}

func WellbeingRecap(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Zone   string `json:"zone"`
		Period string `json:"period"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	loc, e := dailymodel.WellbeingZone(s, in.Zone)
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
		return nil, platform.Bad("Select a review period")
	}
	if end.After(now) {
		end = time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	}
	days := int(math.Round(end.Sub(from).Hours() / 24))
	date := end.AddDate(0, 0, -1)
	var totals []healthmodel.HealthDay
	keys := []string{"work", "planned", "focus", "screen", "completed", "switches", "named places", "overtime"}
	if a.App == "health" {
		keys = []string{"sleep", "steps", "exercise", "kcal", "protein", "water", "heart", "HRV", "oxygen", "resting heart", "body fat", "weight", "sodium mg", "calcium mg", "potassium mg", "iron mg"}
		base, e := HealthPeriod(s, a, healthmodel.HealthInput{Day: date.Format(time.DateOnly), Days: days, Zone: loc.String()})
		if e != nil {
			return nil, e
		}
		totals = base.(platform.Fields)["days"].([]healthmodel.HealthDay)
	} else {
		var t dailymodel.FocusState
		if m, ok, e := dailymodel.WellbeingSource(s, a, "mind", false); e != nil {
			return nil, e
		} else if ok {
			t, e = dailymodel.WellbeingFocus(m)
			if e != nil {
				return nil, e
			}
			if e = m.Check(); e != nil {
				return nil, e
			}
		}
		items, records, e := WellbeingCalendar(a, strings.Fields("preferences usage browser timeline work event appointment shift block plan task completion place budget classification"), true)
		if e != nil {
			return nil, e
		}
		report := DailyReport(date, days, records, nil, nil, t, nil, items)
		for _, d := range report["days"].([]dailymodel.DailyDay) {
			totals = append(totals, healthmodel.HealthDay{Day: d.Day, Values: d.Values})
		}
	}
	result := []platform.Fields{}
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
		result = append(result, platform.Fields{"metric": key, "mean": math.Round(total*10/float64(n)) / 10, "total": math.Round(total*10) / 10, "observed": n, "best": slices.Max(v)})
	}
	return platform.Fields{"from": from.Format(time.DateOnly), "to": date.Format(time.DateOnly), "days": days, "metrics": result, "period": in.Period, "year": strconv.Itoa(date.Year())}, nil
}
