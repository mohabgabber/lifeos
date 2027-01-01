package model

import (
	"bytes"
	"context"
	"errors"
	ical "github.com/emersion/go-ical"
	"lifeos/backend/internal/platform"
	"sort"
	"strings"
	"time"
)

// Encrypted as one private item. Never serialize the subscription itself in a
// board, offline export, telemetry, notification or browser response.
type CalendarSubscription struct {
	URL, Name, Zone string
	Checked         int64
	Failed          bool
	Events          []SubscriptionEvent
}

type SubscriptionEvent struct {
	ID, Title  string
	Start, End int64
}

func ParseSubscription(ctx context.Context, raw []byte, zone string, now time.Time) (result []SubscriptionEvent, err error) {
	invalid := errors.New("unsupported calendar")
	defer func() {
		if recover() != nil {
			result = nil
			err = invalid
		}
	}()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, invalid
	}
	cal, err := ical.NewDecoder(bytes.NewReader(raw)).Decode()
	if err != nil {
		return nil, invalid
	}
	start, end := now.AddDate(0, 0, -31), now.AddDate(0, 0, 93)
	found := map[string]SubscriptionEvent{}
	exceptions := map[string]bool{}
	events := cal.Events()
	for _, ev := range events {
		if ev.Props.Get("RECURRENCE-ID") == nil {
			continue
		}
		uid, _ := ev.Props.Text("UID")
		dt, e := ev.Props.DateTime("RECURRENCE-ID", loc)
		if e != nil {
			return nil, invalid
		}
		exceptions[platform.Digest(uid+"|"+dt.UTC().Format(time.RFC3339))] = true
	}
	for _, ev := range events {
		if ctx.Err() != nil {
			return nil, invalid
		}
		status, _ := ev.Props.Text("STATUS")
		if strings.EqualFold(status, "CANCELLED") {
			continue
		}
		uid, _ := ev.Props.Text("UID")
		title, _ := ev.Props.Text("SUMMARY")
		if strings.TrimSpace(title) == "" {
			title = "Busy"
		}
		if runes := []rune(title); len(runes) > 95 {
			title = string(runes[:94]) + "…"
		}
		at, e := ev.DateTimeStart(loc)
		if e != nil || at.IsZero() || uid == "" {
			return nil, invalid
		}
		until, e := ev.DateTimeEnd(loc)
		if e != nil {
			return nil, invalid
		}
		if until.IsZero() || until.Equal(at) {
			until = at.Add(time.Minute)
		}
		duration := until.Sub(at)
		if duration < 0 {
			return nil, invalid
		}
		// DATE values are civil days. Their elapsed duration changes at DST
		// boundaries, including for repeated all-day occurrences.
		var days int
		if prop := ev.Props.Get("DTSTART"); prop != nil && len(prop.Value) == 8 {
			days = 1
			if finish := ev.Props.Get("DTEND"); finish != nil {
				first, e := time.Parse("20060102", prop.Value)
				if e != nil {
					return nil, invalid
				}
				last, e := time.Parse("20060102", finish.Value)
				if e != nil || !last.After(first) {
					return nil, invalid
				}
				days = int(last.Sub(first) / (24 * time.Hour))
			} else if ev.Props.Get("DURATION") != nil {
				if duration <= 0 || duration%(24*time.Hour) != 0 {
					return nil, invalid
				}
				days = int(duration / (24 * time.Hour))
			}
		}
		add := func(t time.Time) {
			finish := t.Add(duration)
			if days > 0 {
				finish = t.AddDate(0, 0, days)
			}
			if t.After(end) || finish.Before(start) {
				return
			}
			id := platform.Digest(uid + "|" + t.UTC().Format(time.RFC3339))
			if exceptions[id] && ev.Props.Get("RECURRENCE-ID") == nil {
				return
			}
			found[id] = SubscriptionEvent{id, title, t.UnixMilli(), finish.UnixMilli()}
		}
		rule := ev.Props.Get("RRULE")
		if rule == nil {
			add(at)
			continue
		}
		// Keep untrusted recurrence expansion bounded. No subdaily or cartesian
		// time selectors, even if their first occurrence is outside this window.
		if len(rule.Value) > 512 || strings.Count(rule.Value, ",") > 32 || at.Before(now.AddDate(-150, 0, 0)) {
			return nil, invalid
		}
		for _, part := range strings.Split(strings.ToUpper(rule.Value), ";") {
			key, val, _ := strings.Cut(part, "=")
			switch key {
			case "FREQ":
				if val != "DAILY" && val != "WEEKLY" && val != "MONTHLY" && val != "YEARLY" {
					return nil, invalid
				}
			case "BYSECOND", "BYMINUTE", "BYHOUR":
				if strings.Contains(val, ",") {
					return nil, invalid
				}
			}
		}
		for _, key := range []string{"EXDATE", "RDATE"} {
			var split []ical.Prop
			for _, p := range ev.Props[key] {
				for _, v := range strings.Split(p.Value, ",") {
					cp := p
					cp.Value = v
					split = append(split, cp)
				}
			}
			ev.Props[key] = split
		}
		set, e := ev.RecurrenceSet(loc)
		if e != nil || set == nil {
			return nil, invalid
		}
		next := set.Iterator()
		for i := 0; ; i++ {
			if i > 60000 || ctx.Err() != nil {
				return nil, invalid
			}
			t, ok := next()
			if !ok || t.After(end) {
				break
			}
			add(t)
		}
	}
	for _, v := range found {
		result = append(result, v)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Start == result[j].Start {
			return result[i].ID < result[j].ID
		}
		return result[i].Start < result[j].Start
	})
	return result, nil
}
