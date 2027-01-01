package daily

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	"math"
	"reflect"
	"testing"
	"time"
)

func TestPersonalExperimentDefinitionAndStop(t *testing.T) {
	def := dailymodel.TrialDefinition{Title: "Try something", Kind: "custom", Days: 7, Metric: "focus"}
	for _, mutate := range []func(*dailymodel.TrialDefinition){
		func(d *dailymodel.TrialDefinition) { d.Title = " " },
		func(d *dailymodel.TrialDefinition) { d.Days = 0 },
		func(d *dailymodel.TrialDefinition) { d.Kind = "training"; d.Exercise = " " },
		func(d *dailymodel.TrialDefinition) { d.Secondary = d.Metric },
		func(d *dailymodel.TrialDefinition) { d.Kind = "caffeine"; d.Target = 1440 },
		func(d *dailymodel.TrialDefinition) { d.Kind = "walking"; d.Target = 0 },
		func(d *dailymodel.TrialDefinition) { d.Baseline = 5 },
	} {
		invalid := def
		mutate(&invalid)
		if invalid.Valid() {
			t.Errorf("invalid definition accepted: %+v", invalid)
		}
	}
	shelf := dailymodel.TrialShelf{}
	cmd := dailymodel.TrialCommand{Op: "start", ID: "custom-test-123", Definition: def}
	if err := shelf.Change(cmd, "2026-12-13"); err != nil {
		t.Fatal(err)
	}
	cmd.Op = "stop"
	if err := shelf.Change(cmd, "2026-12-14"); err != nil {
		t.Fatal(err)
	}
	if shelf.Runs[0].Complete("2026-12-29") || len(shelf.Runs[0].Dates("2026-12-29")) != 2 {
		t.Fatal("stopped run continued or earned completion")
	}
	cmd.Op = "keep"
	if shelf.Change(cmd, "2026-12-29") == nil {
		t.Fatal("stopped run converted to a goal")
	}
}

func TestPersonalExperimentAdherenceNeedsEvidence(t *testing.T) {
	for _, tc := range []struct {
		kind, metric string
		target       int
		actual       float64
		want         string
	}{
		{"walking", "steps", 8000, 0, "no"},
		{"walking", "steps", 8000, 8000, "yes"},
		{"social", "social morning", 0, 1, "no"},
		{"screens", "screen before bed", 0, 1, "no"},
		{"caffeine", "last caffeine", 960, 960, "no"},
		{"caffeine", "last caffeine", 960, 959, "unknown"},
		{"bedtime", "bed", 0, 1471, "no"},
		{"bedtime", "bed", 0, 1410, "yes"},
	} {
		def := dailymodel.TrialDefinition{Kind: tc.kind, Target: tc.target}
		if got := dailymodel.TrialStatus(def, nil); got != "unknown" {
			t.Errorf("missing %s treated as %s", tc.kind, got)
		}
		if got := dailymodel.TrialStatus(def, map[string]float64{tc.metric: tc.actual}); got != tc.want {
			t.Errorf("%s %v: got %s want %s", tc.kind, tc.actual, got, tc.want)
		}
	}
}

func TestPersonalExperimentNightAndNextMorning(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// Imported sleep is timestamped in UTC. During the spring clock change,
	// Sat 23:45 to Sun 08:00 represents 7h15m, even with two device records.
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 3, day, hour, minute, 0, 0, loc).UTC()
	}
	nap := func(start, end time.Time) healthmodel.HealthRow {
		return healthmodel.HealthRow{Entry: healthmodel.HealthEntry{Type: "sleep", At: start, End: end}}
	}
	data := map[string]map[string]float64{
		"2026-03-07": {"morning focus": 10},
		"2026-03-08": {"morning focus": 55},
		"2026-03-09": {},
		"2026-03-10": {},
	}
	dailyrecords.AddNightData(data, []healthmodel.HealthRow{
		nap(at(8, 0, 5), at(8, 8, 0)),
		nap(at(7, 23, 45), at(8, 4, 0)),
		nap(at(7, 23, 45), at(8, 4, 0)),
		nap(at(8, 14, 0), at(8, 15, 0)),
		nap(at(9, 0, 15), at(9, 6, 30)),
		nap(at(9, 22, 0), at(9, 21, 0)),
		nap(at(4, 21, 0), at(5, 5, 0)),
	}, loc, "")
	run := dailymodel.Trial{Start: "2026-03-07", TrialDefinition: dailymodel.TrialDefinition{Kind: "bedtime", Target: 0, Days: 3, Metric: "sleep", Secondary: "morning focus"}}
	all := dailymodel.TrialRows(run, data, "2026-03-10")
	days := all[len(all)-3:]
	for i, want := range []float64{7.25, 6.25} {
		d := days[i]
		if d.Value == nil || math.Abs(*d.Value-want) > 1e-9 || d.Before || d.Status != "yes" {
			t.Errorf("night %d should be %.2f hours and within 30 min of midnight, got %+v", i, want, d)
		}
	}
	if days[0].Second == nil || *days[0].Second != 55 || days[1].Second != nil {
		t.Error("morning focus must use the following local day and preserve gaps")
	}
	if days[2].Value != nil || days[2].Status != "unknown" || len(data) != 4 {
		t.Fatal("invalid or out-of-range sleep incorrectly added", data)
	}
}

func TestPersonalExperimentComparableTraining(t *testing.T) {
	loc := time.FixedZone("local", 3*3600)
	data := map[string]map[string]float64{}
	var rows []healthmodel.HealthRow
	for i := 1; i <= 6; i++ {
		hour := 8
		n := 25.
		if i%2 == 0 {
			hour = 12
			n = 30
		}
		at := time.Date(2026, 4, i, hour, 0, 0, 0, loc)
		data[dailymodel.LifeKey(at)] = map[string]float64{}
		// Both devices persist kg. Unit is the preferred display unit.
		rows = append(rows, healthmodel.HealthRow{Entry: healthmodel.HealthEntry{Type: "workout", At: at.UTC(), Sets: []healthmodel.WorkoutSet{
			{Exercise: "Squat", Reps: 8, Load: 85},
			{Exercise: "Row", Reps: 8, Load: 68, Warmup: true},
			{Exercise: "Row", Reps: 10, Load: 74, Timed: true},
			{Exercise: "Row (assisted)", Reps: 8, Load: 96},
			{Exercise: "Row · Other gym", Reps: 8, Load: 80},
			{Exercise: "Row", Reps: 0, Load: 95},
			{Exercise: "Row", Reps: 8, Load: 5, Unit: "kg"},
			{Exercise: " row ", Reps: 8, Load: n, Unit: "lb"},
		}}})
	}
	run := dailymodel.Trial{Start: "2026-04-01", TrialDefinition: dailymodel.TrialDefinition{Kind: "training", Exercise: "Row", Days: 6, Metric: "load"}}
	dailyrecords.AddNightData(data, rows, loc, run.Exercise)
	all := dailymodel.TrialRows(run, data, "2026-04-07")
	result := dailymodel.TrialComparison(all, "2026-04-07", true, false)
	if !reflect.DeepEqual(result["before"], []float64{25, 25, 25}) || !reflect.DeepEqual(result["after"], []float64{30, 30, 30}) || result["delta"] != 5.0 {
		t.Fatal("expected same movement in kg grouped by local morning and afternoon", result)
	}
	if _, ok := dailymodel.TrialComparison(all, "2026-04-06", true, false)["delta"]; ok {
		t.Error("today's session must not complete an insufficient sample")
	}
}

func TestPersonalExperimentPartialRecordsAndCorrections(t *testing.T) {
	def := dailymodel.TrialDefinition{Title: "Earlier caffeine cutoff", Kind: "caffeine", Days: 3, Target: 960, Metric: "sleep", Secondary: "energy"}
	shelf := dailymodel.TrialShelf{}
	start := dailymodel.TrialCommand{Op: "start", ID: "caffeine-week-1", Definition: def}
	if err := shelf.Change(start, "2026-04-13"); err != nil {
		t.Fatal(err)
	}
	data := map[string]map[string]float64{
		"2026-04-06": {"sleep": 8, "energy": 4},
		"2026-04-07": {"sleep": 8, "energy": 4},
		"2026-04-08": {"sleep": 8, "energy": 4},
		"2026-04-13": {"sleep": 7, "energy": 4},
		"2026-04-14": {"sleep": 7, "energy": 4},
		"2026-04-15": {},
	}
	at := func(day, hour int) time.Time { return time.Date(2026, 4, day, hour, 0, 0, 0, time.UTC) }
	dailyrecords.AddNightData(data, []healthmodel.HealthRow{
		{Entry: healthmodel.HealthEntry{Type: "meal", At: at(13, 9), Servings: 1, Meal: []healthmodel.FoodPart{{Grams: 100, Minerals: map[string]float64{"caffeine": 32}}}}},
		{Entry: healthmodel.HealthEntry{Type: "meal", At: at(14, 16), Servings: 1, Meal: []healthmodel.FoodPart{{Grams: 100, Minerals: map[string]float64{"caffeine": 32}}}}},
		{Entry: healthmodel.HealthEntry{Type: "custom", At: at(14, 17), Name: "Coffee", Value: 1}},
	}, time.UTC, "")
	rows := func() []dailymodel.TrialDay { return dailymodel.TrialRows(shelf.Runs[0], data, "2026-04-16") }
	initial := rows()
	days := initial[len(initial)-3:]
	if days[0].Status != "unknown" || days[1].Status != "no" || days[2].Value != nil || days[2].Second != nil || days[2].Status != "unknown" {
		t.Fatal("missing meals and energy must remain unknown", days)
	}
	if _, ok := dailymodel.TrialComparison(initial, "2026-04-16", false, false)["delta"]; ok {
		t.Error("cannot claim a result for two observations")
	}
	if data["2026-04-14"]["last caffeine"] != 1020 {
		t.Fatal("wrong last drink")
	}
	// A late sensor reading and a corrected check-in should both be reflected
	// without mutating the original observations.
	data["2026-04-15"]["sleep"] = 7
	cmd := dailymodel.TrialCommand{Op: "check", ID: start.ID, Date: "2026-04-15", Check: dailymodel.TrialCheck{Met: "yes", Energy: 3, Note: "Travel"}}
	for i := 0; i < 2; i++ {
		if err := shelf.Change(cmd, "2026-04-16"); err != nil {
			t.Fatal(err)
		}
	}
	if len(shelf.Runs[0].Logs) != 1 || days[2].Value != nil {
		t.Fatal("duplicate or mutable observation")
	}
	if got := dailymodel.TrialComparison(rows(), "2026-04-16", false, false); got["delta"] != -1.0 || got["spread"] != 0.0 {
		t.Fatal("worse outcomes must be reported", got)
	}
	cmd.Check = dailymodel.TrialCheck{Met: "no", Energy: 4, Note: "Corrected"}
	if err := shelf.Change(cmd, "2026-04-16"); err != nil {
		t.Fatal(err)
	}
	fresh := rows()
	if last := fresh[len(fresh)-1]; last.Status != "no" || last.Check.Note != "Corrected" {
		t.Fatal(last)
	}
	if got := dailymodel.TrialComparison(fresh, "2026-04-16", false, true); got["delta"] != 0.0 {
		t.Fatal("unchanged outcome must have zero delta", got)
	}
	for _, bad := range []dailymodel.TrialCommand{
		{Op: "check", ID: start.ID, Date: "2026-04-16"},
		{Op: "check", ID: start.ID, Date: "2026-04-12", Check: dailymodel.TrialCheck{Energy: 6}},
		{Op: "check", ID: start.ID, Date: "2026-04-12", Check: dailymodel.TrialCheck{Met: "maybe"}},
		{Op: "check", ID: start.ID, Date: "2026-02-30"},
	} {
		if shelf.Change(bad, "2026-04-16") == nil {
			t.Errorf("invalid check-in accepted: %+v", bad)
		}
	}
}

func TestPersonalExperimentBaselineDoesNotReuseWeekdays(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	rows := []dailymodel.TrialDay{
		{Date: "2026-05-04", Before: true, Value: v(4)},
		{Date: "2026-05-11", Before: true, Value: v(6)},
		{Date: "2026-05-12", Before: true, Value: v(9)},
		{Date: "2026-05-18", Value: v(8)},
		{Date: "2026-05-25", Value: v(7)},
		{Date: "2026-06-01", Value: v(10)},
	}
	got := dailymodel.TrialComparison(rows, "2026-06-02", false, false)
	if !reflect.DeepEqual(got["before"], []float64{6, 4}) || !reflect.DeepEqual(got["after"], []float64{8, 7}) {
		t.Fatal("must use closest available matching weekdays exactly once", got)
	}
	if _, ok := got["delta"]; ok {
		t.Fatal("insufficient comparable samples", got)
	}
}

func TestPersonalExperimentPauseRepeatAndKeep(t *testing.T) {
	def := dailymodel.TrialDefinition{Title: "Walk each day", Kind: "walking", Target: 8000, Metric: "energy", Days: 3, Baseline: 7}
	start := dailymodel.TrialCommand{Op: "start", Definition: def, ID: "walk-2026-dec-01"}
	shelf := dailymodel.TrialShelf{}
	apply := func(command dailymodel.TrialCommand, date string, wantOK bool) {
		t.Helper()
		if err := shelf.Change(command, date); (err == nil) != wantOK {
			t.Fatalf("%s %s expected success %t, got %v", command.Op, date, wantOK, err)
		}
	}
	apply(start, "2026-12-20", true)
	apply(start, "2026-12-20", true)
	if len(shelf.Runs) != 1 || len(shelf.Runs[0].Dates("2026-12-26")) != 0 {
		t.Fatal("start retried or baseline counted as intervention")
	}
	repeat := start
	repeat.ID = "walk-2027-jan-01"
	repeat.Definition.Target = 9000
	repeat.Definition.Baseline = 0
	apply(repeat, "2026-12-24", false)
	cmd := func(op string) dailymodel.TrialCommand { return dailymodel.TrialCommand{Op: op, ID: start.ID} }
	apply(cmd("pause"), "2026-12-27", true)
	apply(cmd("resume"), "2026-12-30", true)
	apply(cmd("resume"), "2026-12-30", true)
	if dates := shelf.Runs[0].Dates("2027-01-01"); !reflect.DeepEqual(dates, []string{"2026-12-27", "2026-12-30", "2026-12-31"}) {
		t.Fatal("paused days counted", dates)
	}
	apply(dailymodel.TrialCommand{Op: "check", ID: start.ID, Date: "2026-12-29"}, "2027-01-01", false)
	apply(cmd("keep"), "2026-12-31", false)
	apply(cmd("keep"), "2027-01-01", true)
	apply(cmd("keep"), "2027-01-01", true)
	apply(repeat, "2027-01-01", true)
	if len(shelf.Runs) != 2 || len(shelf.Goals) != 1 || shelf.Runs[1].Target != 8000 {
		t.Fatal("incorrect history after retry")
	}
	apply(dailymodel.TrialCommand{Op: "keep", ID: repeat.ID}, "2027-01-04", true)
	raw, err := json.Marshal(shelf)
	if err != nil {
		t.Fatal(err)
	}
	var restored dailymodel.TrialShelf
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored.Goals) != 1 || restored.Goals["walking"].Target != 9000 || restored.Runs[1].Target != 8000 {
		t.Fatal("conversion duplicated goal or lost original history", restored)
	}
	apply(dailymodel.TrialCommand{Op: "remove", ID: repeat.ID}, "2027-01-04", true)
	apply(dailymodel.TrialCommand{Op: "remove", ID: repeat.ID}, "2027-01-04", true)
	if len(shelf.Goals) != 0 || len(shelf.Runs) != 2 {
		t.Fatal("removing goal should preserve both trials")
	}
}
