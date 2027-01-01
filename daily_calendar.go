package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"

	ical "github.com/emersion/go-ical"
)

// Encrypted as one private item. Never serialize the subscription itself in a
// board, offline export, telemetry, notification or browser response.
type calendarSubscription struct {
	URL, Name, Zone string
	Checked         int64
	Failed          bool
	Events          []subscriptionEvent
}
type subscriptionEvent struct {
	ID, Title  string
	Start, End int64
}

// Validate the URL before storing it. The fetcher additionally pins the
// resolved public IP on each connection and repeats its checks on redirects.
func privateCalendarURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if len(u) >= 9 && strings.EqualFold(u[:9], "webcal://") {
		u = "https://" + u[9:]
	}
	parsed, err := podcastURL(u)
	invalid := bad("Use a private HTTPS or webcal calendar link")
	if err != nil {
		return "", invalid
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") || host == "localhost" {
		return "", invalid
	}
	if ip, e := netip.ParseAddr(host); e == nil && !publicMediaIP(ip) {
		return "", invalid
	}
	return u, nil
}

func dailyCalendarAPI(a appRequest, r *http.Request) (any, error) {
	var input struct {
		ID, URL, Name, Zone string
		Version             int
	}
	if err := decode(r, &input); err != nil {
		return nil, err
	}
	if input.ID != "" {
		x, err := a.get(input.ID, true)
		if err != nil || !x.Owned || x.Kind != "subscription" {
			return nil, missing
		}
		return fields{}, a.erase(x.ID, input.Version)
	}
	u, err := privateCalendarURL(input.URL)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if len(name) == 0 || len(name) > 120 {
		return nil, bad("Choose a short calendar name")
	}
	if _, err := time.LoadLocation(input.Zone); err != nil || input.Zone == "" || input.Zone == "Local" {
		return nil, bad("Choose a calendar time zone")
	}
	x, err := a.personal("subscription", digest(u))
	if err != nil {
		return nil, err
	}
	if x.Version > 0 {
		return nil, bad("That calendar is already connected")
	}
	x.Parent = ""
	cfg := calendarSubscription{URL: u, Name: name, Zone: input.Zone}
	events, err := fetchCalendar(a.ctx, cfg)
	if err != nil {
		return nil, bad("Could not read this calendar. Check its private link and recurrence format.")
	}
	cfg.Events = events
	cfg.Checked = time.Now().UnixMilli()
	if data, e := json.Marshal(cfg); e != nil || len(data) > 1<<20 {
		return nil, bad("This subscription has too many events in the current window")
	}
	_, err = a.save(x, cfg)
	return fields{}, err
}
func appendSubscriptions(a appRequest, out fields, all *[]appItem, records *[]dailyRecord) error {
	sources := []fields{}
	cursor := ""
	for {
		items, next, err := a.items([]string{"subscription"}, cursor)
		if err != nil {
			return err
		}
		for _, x := range items {
			if !x.Owned {
				continue
			}
			var c calendarSubscription
			if err = json.Unmarshal(x.Data, &c); err != nil {
				return err
			}
			sources = append(sources, fields{"id": x.ID, "version": x.Version, "name": c.Name, "checked": c.Checked, "failed": c.Failed, "count": len(c.Events)})
			for _, event := range c.Events {
				v := dailyRecord{Kind: "event", Title: event.Title, Source: "Subscribed calendar", Category: c.Name, Zone: c.Zone, Start: event.Start, End: event.End, Repeat: "none"}
				raw, err := json.Marshal(v)
				if err != nil {
					return err
				}
				*records = append(*records, v)
				*all = append(*all, appItem{ID: digest(x.ID + event.ID), Kind: "event", Version: x.Version, Audience: "private", Created: x.Created, Changed: x.Changed, Data: raw})
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	out["calendars"] = sources
	return nil
}

func fetchCalendar(ctx context.Context, c calendarSubscription) ([]subscriptionEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var events []subscriptionEvent
	err := podcastRead(ctx, podcastOrigin{URL: c.URL}, http.Header{"Accept": {"text/calendar"}, "User-Agent": {"LifeOS Calendar"}}, func(res *http.Response) error {
		if res.StatusCode != 200 {
			return errors.New("calendar unavailable")
		}
		const limit = 8 << 20
		raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil || len(raw) > limit {
			return errors.New("invalid response")
		}
		events, err = parseSubscription(ctx, raw, c.Zone, time.Now())
		return err
	})
	return events, err
}

func parseSubscription(ctx context.Context, raw []byte, zone string, now time.Time) (result []subscriptionEvent, err error) {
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
	found := map[string]subscriptionEvent{}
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
		exceptions[digest(uid+"|"+dt.UTC().Format(time.RFC3339))] = true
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
			id := digest(uid + "|" + t.UTC().Format(time.RFC3339))
			if exceptions[id] && ev.Props.Get("RECURRENCE-ID") == nil {
				return
			}
			found[id] = subscriptionEvent{id, title, t.UnixMilli(), finish.UnixMilli()}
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

// Refresh outside SQL transactions. Revision matching prevents a slow request
// from recreating an unsubscribed calendar or replacing a newer refresh.
func (s *server) calendarWorker(ctx context.Context) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if s.refreshSubscription(ctx) {
			timer.Reset(time.Second)
		} else {
			timer.Reset(time.Minute)
		}
	}
}
func (s *server) refreshSubscription(ctx context.Context) bool {
	var owner, id string
	err := s.db.QueryRowContext(ctx, `SELECT i.owner,i.id FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.member=i.owner AND p.app=i.app
 WHERE i.app='daily' AND i.kind='subscription' AND i.changed<now()-interval '1 hour'
 AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false))) ORDER BY i.changed LIMIT 1`).Scan(&owner, &id)
	if err != nil {
		return false
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "daily"}}
	x, err := a.get(id, false)
	tx.Rollback()
	var c calendarSubscription
	if err != nil || !x.Owned || x.Kind != "subscription" || json.Unmarshal(x.Data, &c) != nil {
		return false
	}
	events, err := fetchCalendar(ctx, c)
	c.Failed = err != nil
	if !c.Failed {
		candidate := c
		candidate.Events = events
		if data, e := json.Marshal(candidate); e != nil || len(data) > 1<<20 {
			c.Failed = true
		} else {
			c.Events = events
			c.Checked = time.Now().UnixMilli()
		}
	}
	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	a.tx = tx
	if _, err = a.save(x, c); err != nil {
		return false
	}
	return tx.Commit() == nil
}
