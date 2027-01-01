package model

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Regular equity sessions only. https://www.nyse.com/trade/hours-calendars
// Holiday and early-close coverage is intentionally bounded by publication.
var usClosures = calendarDays("2026-01-01 2026-01-19 2026-02-16 2026-04-03 2026-05-25 2026-06-19 2026-07-03 2026-09-07 2026-11-26 2026-12-25 " +
	"2027-01-01 2027-01-18 2027-02-15 2027-03-26 2027-05-31 2027-06-18 2027-07-05 2027-09-06 2027-11-25 2027-12-24 " +
	"2028-01-17 2028-02-21 2028-04-14 2028-05-29 2028-06-19 2028-07-04 2028-09-04 2028-11-23 2028-12-25")

var usShort = calendarDays("2026-11-27 2026-12-24 2027-11-26 2028-07-03 2028-11-24")

func calendarDays(text string) map[string]bool {
	out := map[string]bool{}
	for _, day := range strings.Fields(text) {
		out[day] = true
	}
	return out
}

type venueSession struct {
	open, close string
	confirmed   bool
}

var calendarUpdates = map[string]venueSession{}

// Explicit operator-supplied date entries have priority over ordinary
// hours. Do not infer Egyptian exchange closures from a public holiday list.
func ConfigureCalendar(text string) error {
	if text == "" {
		return nil
	}
	var rows []struct {
		Venue, Day, Open, Close, Source string
		Closed                          bool
	}
	if err := json.Unmarshal([]byte(text), &rows); err != nil {
		return err
	}
	data := map[string]venueSession{}
	for _, r := range rows {
		key := r.Venue + r.Day
		_, dup := data[key]
		if dup || r.Venue != "US" && r.Venue != "EGX" || !MarketDate(r.Day) || strings.TrimSpace(r.Source) == "" {
			return errors.New("invalid exchange day")
		}
		if r.Closed {
			data[key] = venueSession{confirmed: true}
			continue
		}
		_, e1 := time.Parse("15:04", r.Open)
		_, e2 := time.Parse("15:04", r.Close)
		if e1 != nil || e2 != nil || len(r.Open) != 5 || len(r.Close) != 5 || r.Open >= r.Close {
			return errors.New("invalid session hours")
		}
		data[key] = venueSession{r.Open, r.Close, true}
	}
	calendarUpdates = data
	return nil
}

func tradingSession(venue string, day time.Time) venueSession {
	date := day.Format(time.DateOnly)
	if session, ok := calendarUpdates[venue+date]; ok {
		return session
	}
	switch venue {
	case "US":
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday || usClosures[date] {
			return venueSession{confirmed: true}
		}
		if usShort[date] {
			return venueSession{"09:30", "13:00", true}
		}
		return venueSession{"09:30", "16:00", day.Year() >= 2026 && day.Year() <= 2028}
	case "EGX":
		if day.Weekday() == time.Friday || day.Weekday() == time.Saturday {
			return venueSession{confirmed: true}
		}
		return venueSession{"10:00", "14:30", false}
	}
	return venueSession{}
}

func (l *Listing) setSession(now time.Time) {
	if l.Kind != "stock" {
		return
	}
	l.SessionState = "unconfirmed"
	zone, err := time.LoadLocation(l.Zone)
	if err != nil {
		return
	}
	local := now.In(zone)
	session := tradingSession(l.Venue, local)
	l.SessionOpen, l.SessionClose = session.open, session.close
	if !session.confirmed {
		return
	}
	l.SessionState = "closed"
	hm := local.Format("15:04")
	if hm >= session.open && hm < session.close {
		l.SessionState = "open"
	}
}

func incompletePeriod(l Listing, bucket, interval, days string, now time.Time) bool {
	if l.Kind != "stock" {
		return interval != "day"
	}
	zone, err := time.LoadLocation(l.Zone)
	if err != nil {
		return true
	}
	start, err := time.Parse(time.DateOnly, bucket)
	if err != nil {
		return true
	}
	end := start.AddDate(0, 0, 1)
	switch interval {
	case "week":
		end = start.AddDate(0, 0, 7)
	case "month":
		end = start.AddDate(0, 1, 0)
	}
	actual := map[string]bool{}
	for _, d := range strings.Split(days, ",") {
		actual[d] = true
	}
	local := now.In(zone)
	for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		session := tradingSession(l.Venue, day)
		if !session.confirmed && interval != "day" {
			return true
		}
		if actual[key] != (session.open != "") {
			return true
		}
		if actual[key] && (key > local.Format(time.DateOnly) || key == local.Format(time.DateOnly) && local.Format("15:04") < session.close) {
			return true
		}
	}
	return false
}
