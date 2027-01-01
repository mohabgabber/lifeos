package daily

import (
	dailyrecords "lifeos/backend/daily/records"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestDailyPairedBrowserChanges(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	call := integrationfixtures.SettingsClient(t, &platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)})
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
	board := platform.Fields{"day": day.Format(time.DateOnly), "zone": "UTC", "days": 1}
	send := func(member string, n int, code int) {
		raw := dailyrecords.DailyRecord{Kind: "browser", Title: "Browsing time", Source: "Chrome", Start: day.UnixMilli(), End: day.Add(time.Duration(n) * time.Minute).UnixMilli(), Zone: "UTC", Values: map[string]float64{"site:example.org": float64(n)}}
		changes := []dailyrecords.DailyChange{{Token: platform.RandomID(), Entry: raw, External: "chrome/test-install/one-day"}}
		call(member, "v1/daily/sync", platform.Fields{"day": board["day"], "zone": "UTC", "days": 1, "browserMember": "one", "changes": changes}, code)
	}
	send("two", 12, 403)
	send("one", 12, 200)
	send("one", 8, 200)
	send("one", 12, 200)
	other := call("two", "v1/daily/board", board, 200)
	if len(other["items"].([]any)) != 0 {
		t.Fatal("another account received private time")
	}
	out := call("one", "v1/daily/board", board, 200)
	items := out["items"].([]any)
	if len(items) != 1 {
		t.Fatal("duplicate day snapshots", len(items))
	}
	values := items[0].(map[string]any)["data"].(map[string]any)["values"].(map[string]any)
	if values["site:example.org"] != 12.0 {
		t.Fatal("older sync replaced current totals")
	}
}
