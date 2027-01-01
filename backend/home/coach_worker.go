package home

import (
	"context"
	dailypkg "lifeos/backend/daily"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"strings"
	"time"
)

// Only consider profiles with a current login. Processing a due event never
// renews a session or uses a PIN unlock to read a protected source.
func CoachWorker(s *platform.Server, ctx context.Context) {
	if !dailymodel.CoachConfigured() {
		return
	}
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		rows, e := s.Db.QueryContext(ctx, `SELECT i.owner,i.app FROM lifeos_item i JOIN members m ON m.id=i.owner
 WHERE i.kind='coach-profile' AND i.app IN ('health','daily') AND m.active
 AND EXISTS(SELECT 1 FROM sessions WHERE member=i.owner AND expires>now())
 ORDER BY i.owner,i.app`)
		if e != nil {
			continue
		}
		var candidates [][2]string
		for rows.Next() {
			var key [2]string
			if rows.Scan(&key[0], &key[1]) == nil {
				candidates = append(candidates, key)
			}
		}
		rows.Close()
		for _, key := range candidates {
			if ctx.Err() != nil {
				return
			}
			scheduledCoach(s, ctx, key[0], key[1])
		}
	}
}

func scheduledCoach(s *platform.Server, parent context.Context, owner, app string) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return
	}
	defer tx.Rollback()
	var login platform.AppSession
	login.ID = owner
	login.App = app
	// Never include data from a separate locked source, even if the user
	// temporarily unlocked it on an interactive client.
	if tx.QueryRowContext(ctx, `SELECT m.role,s.digest FROM members m JOIN sessions s ON s.member=m.id
 WHERE m.active AND m.id=$1 AND s.expires>now()+interval '1 minute'
 AND NOT EXISTS(SELECT 1 FROM lifeos_app_lock k WHERE k.member=m.id AND k.app IN ($2,'daily','mind'))
 ORDER BY s.expires DESC LIMIT 1`, owner, app).Scan(&login.Role, &login.Session) != nil {
		return
	}
	gate, e := s.AppPolicy(ctx, tx, login)
	if e != nil || gate.Restricted || gate.Protected || gate.Check() != nil {
		return
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
	_, p, e := dailymodel.GetCoach(a)
	if e != nil || p["cloud"] != "yes" || p["events"] != "yes" {
		return
	}
	loc := s.Zone
	if loc == nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	date := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var days []healthmodel.HealthDay
	switch app {
	case "health":
		base, e := dailyrecords.HealthPeriod(s, a, healthmodel.HealthInput{Day: date.Format(time.DateOnly), Zone: loc.String(), Days: 14})
		if e != nil {
			return
		}
		days = base.(platform.Fields)["days"].([]healthmodel.HealthDay)
	case "daily":
		m, ok, e := dailymodel.WellbeingSource(s, a, "mind", false)
		if e != nil || !ok || m.Protected {
			return
		}
		focus, e := dailymodel.WellbeingFocus(m)
		if e != nil {
			return
		}
		items, records, e := dailyrecords.WellbeingCalendar(a, strings.Fields("preferences usage browser timeline work event appointment shift block plan task completion budget classification"), false)
		if e != nil {
			return
		}
		report := dailyrecords.DailyReport(date, 14, records, nil, nil, focus, nil, items)
		for _, d := range report["days"].([]dailymodel.DailyDay) {
			days = append(days, healthmodel.HealthDay{Day: d.Day, Values: d.Values})
		}
	default:
		return
	}
	if _, e = dailypkg.CoachReport(s, a, dailyrecords.CoachInput{Op: "read", Days: days}); e == nil {
		_ = tx.Commit()
	}
}
