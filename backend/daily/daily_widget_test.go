package daily

import (
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	"strings"
	"testing"
	"time"
)

func TestDailyWidgetCounterReconciliation(t *testing.T) {
	z, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 3, 8, 0, 0, 0, 0, z)
	v := healthmodel.HealthEntry{Type: "steps", At: day, End: day.AddDate(0, 0, 1), Mode: "sensor", Source: "Phone sensor", External: "steps/2026-03-08/" + z.String(), Value: 300}
	rows := []healthmodel.HealthRow{{Entry: v}}
	if !dailyrecords.WidgetPhoneOnly(rows, day, 300, true) || dailyrecords.WidgetPhoneOnly(rows, day, 301, true) || dailyrecords.WidgetPhoneOnly(append(rows, rows[0]), day, 300, true) {
		t.Fatal("phone-only binding")
	}
	for _, mode := range strings.Fields("adjustment interval override") {
		rows[0].Entry.Mode = mode
		if dailyrecords.WidgetPhoneOnly(rows, day, 300, true) {
			t.Fatal(mode)
		}
	}
}
