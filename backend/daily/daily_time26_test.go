package daily

import (
	dailymodel "lifeos/backend/daily/model"
	"testing"
	"time"
)

func TestDailyTimeActivities(t *testing.T) {
	s := dailymodel.DefaultFocus()
	start := int64(1777000000000)
	apply := func(at int64, input dailymodel.MindInput) {
		t.Helper()
		if err := s.Change(input, start+at, "device"); err != nil {
			t.Fatal(err)
		}
	}
	apply(0, dailymodel.MindInput{Command: "start", Mode: "Countdown", Activity: "Learning", Plan: s.Plan})
	apply(15000, dailymodel.MindInput{Command: "link", Link: "second"})
	apply(30000, dailymodel.MindInput{Command: "pause"})
	apply(90000, dailymodel.MindInput{Command: "resume"})
	deadline := s.End
	if !s.Advance(deadline+60000, false) || s.Phase != "elapsed" || s.Elapsed != 1200000 || len(s.History) != 0 {
		t.Fatalf("unexpected countdown state %+v", s)
	}
	apply(deadline-start+90000, dailymodel.MindInput{Command: "continue"})
	apply(deadline-start+150000, dailymodel.MindInput{Command: "finish"})
	if s.Elapsed != 1260000 || len(s.Segments) != 4 || s.Segments[0].Link != "" || s.Segments[1].Link != "second" {
		t.Fatal(s)
	}
	prev := s.Segments[0]
	apply(deadline-start+150000, dailymodel.MindInput{Command: "edit-segment", Segment: prev.ID, Start: prev.Start, End: prev.End, Split: prev.Start + 5000, Activity: "Work"})
	if len(s.Segments) != 5 || s.Segments[1].Activity != "Learning" {
		t.Fatal(s.Segments)
	}
	apply(deadline-start+150000, dailymodel.MindInput{Command: "undo"})
	if len(s.Segments) != 5 || s.Segments[0].ID != prev.ID || s.Segments[0].End != s.Segments[0].Start {
		t.Fatal("lost rollback identity")
	}
}

func TestDailyTimeLimitWindows(t *testing.T) {
	g := dailymodel.LimitGroup{ID: "social-media", Zone: "America/New_York", WeekStart: 1, Daily: 60, Weekend: 90, Weekly: 360, Opens: 10, Ranges: []dailymodel.LimitRange{{Days: []int{6}, From: 1380, To: 480, Rule: "Blocked"}}}
	zone, err := time.LoadLocation(g.Zone)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 8, 7, 30, 0, 0, zone)
	day, _ := g.Window(now)
	if day.AddDate(0, 0, 1).Sub(day) != 23*time.Hour || g.Rule(now) != "Blocked" {
		t.Fatal(day)
	}
	now = now.AddDate(0, 0, 1)
	end := now.UnixMilli()
	events := []dailymodel.LimitInterval{{Group: g.ID, Start: end - 40*60000, End: end - 15*60000}, {Group: g.ID, Start: end - 20*60000, End: end - 15*60000}, {Group: g.ID, Start: end - 15*60000, End: end}}
	v := g.View(now, events, []dailymodel.LimitLease{{Group: g.ID, Device: "phone", Balance: 120000, Until: end + 10000}}, "pc")
	if v.Used != 40*60000 || v.Remaining != 18*60000 || v.Blocked != "" {
		t.Fatal(v)
	}
}

func TestDailyReminderAckLoss(t *testing.T) {
	var c dailymodel.ReminderWindow
	in := dailymodel.ReminderInput{Action: "claim", Cadence: 60}
	now := time.Now().UnixMilli()
	if c.Change(in, "pc", now) || !c.Change(in, "pc", now+3600000) || c.Change(in, "phone", now+3601000) {
		t.Fatal(c)
	}
	c.Change(dailymodel.ReminderInput{Action: "shown", ID: c.ID}, "pc", now+3602000)
	c.Change(dailymodel.ReminderInput{Action: "failed", ID: c.ID}, "pc", now+3603000)
	if c.Change(in, "phone", now+3700000) {
		t.Fatal("duplicated delivery")
	}
}

func TestLimitLeaseConcurrency(t *testing.T) {
	now := time.Date(2028, 1, 5, 11, 0, 0, 0, time.UTC)
	at := now.UnixMilli()
	g := dailymodel.LimitGroup{ID: "test", Daily: 3, Zone: "UTC", WeekStart: 1}
	book := dailymodel.LimitBook{}
	pc := g.View(now, nil, book.Leases, "pc")
	if !book.Reserve(&pc, "pc", at) || pc.Offline != 120000 {
		t.Fatal(pc)
	}
	phone := g.View(now, nil, book.Leases, "phone")
	if !book.Reserve(&phone, "phone", at) || phone.Offline != 60000 {
		t.Fatal(phone)
	}
	other := g.View(now, nil, book.Leases, "browser")
	if other.Remaining != 0 || book.Reserve(&other, "browser", at) {
		t.Fatal(other)
	}
	if !book.Reconcile(dailymodel.LimitInterval{Group: "test", Device: "phone", Start: at, End: at + 10000}) {
		t.Fatal("usage")
	}
	if book.Leases[1].Balance != 50000 {
		t.Fatal(book)
	}
	if book.Reconcile(dailymodel.LimitInterval{Group: "test", Device: "phone", Event: "exit", Start: at - 5000, End: at - 5000}) {
		t.Fatal("delayed exit affected a newer lease")
	}
	if !book.Reconcile(dailymodel.LimitInterval{Group: "test", Device: "phone", Event: "exit", Start: at + 10000, End: at + 10000}) {
		t.Fatal("no unused time returned")
	}
	if len(book.Leases) != 1 || book.Leases[0].Device != "pc" {
		t.Fatal(book)
	}
	after := g.View(now.Add(10*time.Second), []dailymodel.LimitInterval{{Group: "test", Device: "phone", Start: at, End: at + 10000}}, book.Leases, "browser")
	if after.Remaining != 50000 {
		t.Fatal(after)
	}
}

func TestReminderSelection(t *testing.T) {
	const now int64 = 1700000000000
	v := dailymodel.ReminderWindow{Next: now}
	if _, wait := v.Choose("pc", "windows", now, 12000); wait != 2300 {
		t.Fatal("premature claim")
	}
	v.Choose("browser", "browser", now+500, 0)
	v.Choose("phone", "android", now+1000, 0)
	if selected, _ := v.Choose("phone", "android", now+2400, 1400); selected != "browser" {
		t.Fatal(selected)
	}
	if !v.Change(dailymodel.ReminderInput{Action: "claim", Cadence: 20}, "browser", now+2400) {
		t.Fatal("no claim")
	}
	first := v.ID
	v.Change(dailymodel.ReminderInput{Action: "failed", ID: first}, "browser", now+2600)
	if selected, _ := v.Choose("pc", "windows", now+3000, 15000); selected != "phone" {
		t.Fatal(selected)
	}
	if !v.Change(dailymodel.ReminderInput{Action: "claim", Cadence: 20}, "phone", now+3000) || v.ID != first {
		t.Fatal("lost occurrence")
	}
	v.Change(dailymodel.ReminderInput{Action: "shown", ID: first}, "phone", now+3200)
	v.Change(dailymodel.ReminderInput{Action: "failed", ID: first}, "phone", now+3400)
	if v.Next <= now+3400 {
		t.Fatal("reassigned a shown occurrence")
	}
}

func TestLimitDelayAndTrends(t *testing.T) {
	now := time.Date(2026, time.March, 5, 12, 0, 0, 0, time.UTC)
	first := now.UnixMilli() - 900000
	g := dailymodel.LimitGroup{ID: "budget-1", Zone: "UTC", WeekStart: 1, Daily: 30, Delay: 20, Hold: 10, Progressive: true, Rotation: []string{"Arithmetic", "Memory"}}
	rows := []dailymodel.LimitInterval{{Group: g.ID, Start: first, End: first, Event: "open", Challenge: "Arithmetic"}, {Group: g.ID, Start: first, End: first + 60000}, {Group: g.ID, Start: first + 30000, End: first + 90000}}
	v := g.View(now, rows, nil, "")
	if v.DelayCap != 20 || v.Delay != 5 || v.Intervention != "Memory" {
		t.Fatal(v)
	}
	summary := g.History(now, rows)
	if summary["days"].([14]int64)[13] != 90000 {
		t.Fatal("overlapping sessions double charged")
	}
	book := dailymodel.LimitBook{Groups: []dailymodel.LimitGroup{g}}
	next := g
	next.Daily = 60
	if book.CoolingPeriod([]dailymodel.LimitGroup{next}) != 10 || book.CoolingPeriod(book.Groups) != 0 {
		t.Fatal("wrong hold")
	}
	book.Scheduled = []dailymodel.LimitGroup{next}
	book.Effective = now.UnixMilli()
	if book.Advance(book.Effective-1) || !book.Advance(book.Effective) || book.Groups[0].Daily != 60 {
		t.Fatal("schedule timing")
	}
}

func TestDailyMidnightAcrossClockAndLegacyHistory(t *testing.T) {
	loc := time.FixedZone("local", 2*3600)
	start := time.Date(2026, 3, 31, 23, 58, 0, 0, loc).UnixMilli()
	end := start + 300000
	state := dailymodel.FocusState{Segments: []dailymodel.TimeSegment{{Session: "round", Round: 1, Mode: "Focus", Start: start, End: end}}, History: []dailymodel.FocusRound{{Session: "round", Round: 1, At: end, Minutes: 5}}}
	totals := map[string]float64{}
	state.EachTrackedSegment(end, func(v dailymodel.TimeSegment) {
		v.ClockMinutes(loc, func(date string, value float64) { totals[date] += value })
	})
	if len(totals) != 2 || totals["2026-03-31"] != 2 || totals["2026-04-01"] != 3 {
		t.Fatal(totals)
	}
}

func TestDailyObservedLimitDays(t *testing.T) {
	g := dailymodel.LimitGroup{ID: "budget", Zone: "UTC", Daily: 3, WeekStart: 1}
	now := time.Date(2026, 2, 2, 9, 30, 0, 0, time.UTC)
	first := now.Add(-24 * time.Hour).UnixMilli()
	events := []dailymodel.LimitInterval{
		{Group: g.ID, Start: first, End: first, Event: "open", Challenge: "Pause", Device: "a"},
		{Group: g.ID, Start: first, End: first + 120000, Device: "a"},
		{Group: g.ID, Start: first + 60000, End: first + 180000, Device: "b"},
		{Group: g.ID, Start: first + 120000, End: first + 120000, Event: "leave", Device: "a"},
	}
	stats := g.History(now, events)
	if stats["observed"] != 1 || stats["within"] != 1 || stats["longest"] != int64(180000) || stats["exits"].(map[string]int)["Pause"] != 1 || stats["following"].(map[string]int64)["Pause"] != 120000 {
		t.Fatal(stats)
	}
}

func TestOfflineClockLostAcknowledgement(t *testing.T) {
	tmr := dailymodel.FocusState{OfflineID: "clock-receipt", OfflineRevision: 5, OfflineOwner: "android"}
	for _, c := range []struct {
		device  string
		version int
		skip    bool
	}{{"android", 5, true}, {"android", 6, false}, {"windows", 5, false}} {
		in := dailymodel.MindInput{Version: 4, Command: "offline", Offline: []dailymodel.OfflineClockCommand{{Receipt: "clock-receipt"}, {Receipt: "clock-follow-up"}}}
		tmr.PendingSuffix(&in, c.version, c.device)
		if (len(in.Offline) == 1) != c.skip || (in.Version == 5) != c.skip {
			t.Fatal(c, in)
		}
	}
	in := dailymodel.MindInput{Version: 4, Command: "offline", Offline: []dailymodel.OfflineClockCommand{{Receipt: "clock-receipt"}}}
	tmr.PendingSuffix(&in, 5, "android")
	if in.Command != "" || in.Version != -1 {
		t.Fatal(in)
	}
}

func TestDailyGroupMergeReservations(t *testing.T) {
	now := time.Date(2026, 8, 9, 10, 0, 0, 0, time.UTC)
	at := now.UnixMilli()
	first := dailymodel.LimitGroup{ID: "first-group", Targets: []string{"test.app"}, Daily: 10, Zone: "UTC", WeekStart: 1, BaselineAt: at - 120000, Baseline: 60000}
	second := dailymodel.LimitGroup{ID: "second-group", Targets: []string{"other.app"}, Daily: 10, Zone: "UTC", WeekStart: 1}
	book := dailymodel.LimitBook{Groups: []dailymodel.LimitGroup{first, second}, Leases: []dailymodel.LimitLease{
		{Group: first.ID, Device: "phone", Balance: 90000, Since: at - 1000, Until: at + 60000},
		{Group: second.ID, Device: "phone", Balance: 30000, Since: at - 1000, Until: at + 60000},
	}}
	second.Targets = append(second.Targets, first.Targets...)
	book.ReplaceGroups([]dailymodel.LimitGroup{second}, at)
	view := book.Groups[0].View(now, nil, book.Leases, "desktop")
	if view.Remaining != 420000 || view.Used != 60000 {
		t.Fatalf("merged view %+v", view)
	}
	view = book.Groups[0].View(now.AddDate(0, 0, 1), nil, book.Leases, "desktop")
	if view.Used != 0 || view.Remaining != 600000 {
		t.Fatalf("baseline did not expire %+v", view)
	}
}

func TestDailySingleDayAndSites(t *testing.T) {
	g := dailymodel.LimitGroup{ID: "daily-123", Name: "Apps", Daily: 10, Zone: "UTC", WeekStart: 1, Targets: []string{"site:example.com"}, Intervention: "Pause", Once: true, ActiveDay: "2026-08-23"}
	day := time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC)
	if g.Rule(day) != "Restricted" || g.Rule(day.AddDate(0, 0, 1)) != "Allowed" {
		t.Fatal("one-day gate")
	}
	if err := dailymodel.ValidateLimitGroups([]dailymodel.LimitGroup{g}); err != nil {
		t.Fatal(err)
	}
	h := g
	h.ID = "daily-456"
	h.Targets = []string{"site:news.example.com"}
	if dailymodel.ValidateLimitGroups([]dailymodel.LimitGroup{g, h}) == nil {
		t.Fatal("overlapping site assignments")
	}
}
