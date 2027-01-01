package model

import (
	"slices"
	"time"
)

// Propose a schedule, never an action. Only the member's visible board rows
// and completed focus rounds participate. Never copy a work or session title.
type DailyPattern struct {
	Code     string `json:"code"`
	Kind     string `json:"kind"`
	Routine  string `json:"routine,omitempty"`
	Revision int    `json:"revision,omitempty"`
	Count    int    `json:"count"`
	Days     int    `json:"days"`
	From     string `json:"from"`
	To       string `json:"to"`
	Start    int64  `json:"start"`
	Minutes  int    `json:"minutes"`
	Repeat   string `json:"repeat"`
}

type DailySample struct {
	At      time.Time `json:"-"`
	Minutes int       `json:"-"`
}

type DailySamples map[string]DailySample

func weekendDay(d time.Weekday, weekend string) bool {
	if weekend == "fri-sat" {
		return d == time.Friday || d == time.Saturday
	}
	return d == time.Saturday || d == time.Sunday
}

func (samples DailySamples) Schedule(date time.Time, weekend string, minimum int) DailyPattern {
	result := DailyPattern{Days: len(samples)}
	if len(samples) < minimum {
		return result
	}
	// Median clock time resists an unusually early or late start. Do not infer
	// overnight regularity by treating adjacent dates as the same observation.
	var times []int
	minute := func(t time.Time) int { return t.Hour()*60 + t.Minute() }
	for _, x := range samples {
		times = append(times, minute(x.At))
	}
	slices.Sort(times)
	center := times[len(times)/2]
	var lengths []int
	var days [7]bool
	var first, last time.Time
	for _, x := range samples {
		if n := minute(x.At) - center; n < -30 || n > 30 {
			continue
		}
		lengths = append(lengths, x.Minutes)
		days[x.At.Weekday()] = true
		if first.IsZero() || first.After(x.At) {
			first = x.At
		}
		if last.Before(x.At) {
			last = x.At
		}
	}
	// Two calendar weeks, recent evidence and at least 70% consistency.
	if len(lengths) < minimum || len(lengths)*10 < len(samples)*7 ||
		first.AddDate(0, 0, 7).Format(time.DateOnly) > last.Format(time.DateOnly) || last.Before(date.AddDate(0, 0, -7)) {
		return result
	}
	work, rest := 0, 0
	for d, seen := range days {
		if !seen {
			continue
		}
		if weekendDay(time.Weekday(d), weekend) {
			rest++
		} else {
			work++
		}
	}
	switch {
	case work == 0 && rest == 2:
		result.Repeat = "weekends"
	case rest == 0 && work >= 3:
		result.Repeat = "weekdays"
	case rest == 2 && work >= 4:
		result.Repeat = "daily"
	default:
		return result
	}
	slices.Sort(lengths)
	result.Minutes = lengths[len(lengths)/2]

	for i := 1; i <= 7; i++ {
		day := date.AddDate(0, 0, i)
		if result.Repeat != "daily" && weekendDay(day.Weekday(), weekend) != (result.Repeat == "weekends") {
			continue
		}
		next := time.Date(day.Year(), day.Month(), day.Day(), center/60, center%60, 0, 0, date.Location())
		if minute(next) != center || next.Day() != day.Day() {
			continue
		}
		result.Start = next.UnixMilli()
		result.Count = len(lengths)
		break
	}
	return result
}
