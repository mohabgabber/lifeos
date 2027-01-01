package health

import (
	healthmodel "lifeos/backend/health/model"
	"testing"
	"time"
)

func TestHealthReconciliation(t *testing.T) {
	day := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	row := func(name, mode string, x, y int, n float64) healthmodel.HealthRow {
		return healthmodel.HealthRow{Changed: day.Add(time.Duration(n) * time.Second), Entry: healthmodel.HealthEntry{Type: name, Mode: mode, At: day.Add(time.Duration(x) * time.Hour), End: day.Add(time.Duration(y) * time.Hour), Value: n}}
	}
	list := []healthmodel.HealthRow{row("steps", "sensor", 0, 24, 1200), row("steps", "sensor", 0, 24, 2400), row("steps", "interval", 5, 7, 500), row("steps", "adjustment", 10, 10, -50), row("sleep", "", -1, 6, 7), row("sleep", "", 4, 7, 3), row("workout", "", -1, 1, 0)}
	d := healthmodel.HealthDays(list, day, 3)
	if d[2].Values["steps"] != 2650 || d[2].Values["sleep"] != 7 || d[1].Values["sleep"] != 1 || d[1].Values["exercise"] != 60 || len(d[0].Values) != 0 {
		t.Fatal(d)
	}
	list = append(list, row("steps", "override", 8, 8, 12))
	if healthmodel.HealthDays(list, day, 1)[0].Values["steps"] != 12 {
		t.Fatal("full day override")
	}
	paris, _ := time.LoadLocation("Europe/Paris")
	shifted := healthmodel.HealthDays(list[len(list)-2:len(list)-1], time.Date(2026, 5, 5, 0, 0, 0, 0, paris), 1)
	if shifted[0].Values["exercise"] != 120 {
		t.Fatal("travel day", shifted)
	}
}
