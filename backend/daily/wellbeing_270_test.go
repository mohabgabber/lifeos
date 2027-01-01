package daily

import (
	dailymodel "lifeos/backend/daily/model"
	"testing"
	"time"
)

func TestActiveMinutesAcrossDevices(t *testing.T) {
	var v dailymodel.ReminderWindow
	names := []string{"Look away", "Drink water"}
	periods := map[string]int64{"Look away": 1200000, "Drink water": 3600000}
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC).UnixMilli()
	for i := 0; i < 40; i++ {
		at := now + 30000*int64(i)
		if label := v.Accrue(at, names, periods); label != "" {
			t.Fatal("early", label)
		}
		v.Accrue(at-10, names, periods)
		v.Accrue(at, names, periods)
	}
	if v.Elapsed["Look away"] != 1170000 {
		t.Fatal("time counted twice", v.Elapsed)
	}
	if label := v.Accrue(now+1200000, names, periods); label != "Look away" {
		t.Fatal("not due", label)
	}
	v.SpaceUntil = now + 1380000
	if label := v.Accrue(now+1230000, names, periods); label != "" {
		t.Fatal("two breaks at once", label)
	}
	if label := v.Accrue(now+86400000, names, periods); label != "" || v.Elapsed["Look away"] != 0 || v.Elapsed["Drink water"] != 1230000 {
		t.Fatal("idle credited incorrectly", label, v.Elapsed)
	}
	delete(periods, "Drink water")
	v.Accrue(now+86430000, names[:1], periods)
	if _, found := v.Elapsed["Drink water"]; found {
		t.Fatal("old time survived disabling")
	}
}

func TestTrialPatternAndPendingCheck(t *testing.T) {
	today := "2026-11-05"
	data := map[string]map[string]float64{}
	for i := 1; i <= 28; i++ {
		data[dailymodel.LifeShift(today, -i)] = map[string]float64{"sleep": 8}
	}
	if dailymodel.TrialPattern(data, today) != nil {
		t.Fatal("unlogged caffeine classified")
	}
	for i := 1; i <= 28; i++ {
		v := data[dailymodel.LifeShift(today, -i)]
		if i%2 == 0 {
			v["last caffeine"] = 1080
			v["sleep"] = 7
		} else {
			v["last caffeine"] = 480
		}
	}
	if p := dailymodel.TrialPattern(data, today); p == nil || p["kind"] != "caffeine" {
		t.Fatal("missing pattern")
	}
	var b dailymodel.TrialShelf
	start := dailymodel.TrialCommand{ID: "test-trial-1234", Op: "start", Definition: dailymodel.TrialDefinition{Title: "Stretching", Kind: "custom", Metric: "work", Days: 7}}
	if e := b.Change(start, today); e != nil {
		t.Fatal(e)
	}
	cmd := dailymodel.TrialCommand{ID: start.ID, Op: "check", Date: today, Check: dailymodel.TrialCheck{Met: "yes"}, Expected: &dailymodel.TrialCheck{}}
	for i := 0; i < 2; i++ {
		if e := b.Change(cmd, today); e != nil {
			t.Fatal(e)
		}
	}
	cmd.Check.Met = "no"
	if e := b.Change(cmd, today); e == nil {
		t.Fatal("stale check replaced newer result")
	}
}
