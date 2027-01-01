package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestDailyIndependentStarts(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	now := time.Now().UTC().Truncate(time.Minute)
	for _, block := range []string{"routineWork", "focusWork"} {
		t.Run(block, func(t *testing.T) {
			tx, e := db.BeginTx(t.Context(), nil)
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback()
			a := platform.AppRequest{Ctx: t.Context(), Tx: tx, AppSession: platform.AppSession{App: "daily", Session: platform.Digest("two"), Member: platform.Member{ID: "two"}}}
			prefs := dailyrecords.DailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Custom", "auto/" + block: "no"}}
			start := now.AddDate(0, 0, -1)
			plan := dailyrecords.DailyRecord{Kind: "routine", Title: "Routine", Repeat: "daily", Zone: "UTC", Start: start.UnixMilli(), End: start.UnixMilli(), Steps: []string{"Stretch"}, Options: map[string]string{"autoStart": "yes", "trigger": "Work"}}
			timer := dailyrecords.DailyRecord{Kind: "profile", Title: "Focus", Repeat: "daily", Zone: "UTC", Start: start.UnixMilli(), End: start.Add(25 * time.Minute).UnixMilli(), Options: map[string]string{"autoFocus": "yes", "focusWhen": "Work"}}
			for _, v := range []dailyrecords.DailyRecord{prefs, plan, timer} {
				if e = dailysessions.DailyApply(a, dailymodel.DailyAccess{"daily": a, "mind": a}, dailyrecords.DailyChange{Entry: v, Token: platform.RandomID()}); e != nil {
					t.Fatal(e)
				}
			}
			if e = dailysessions.DailySignal(a, "Work", now); e != nil {
				t.Fatal(e)
			}
			var routines, timers int
			if e = tx.QueryRow("SELECT count(*) FILTER(WHERE app='daily' AND kind='routine-run'),count(*) FILTER(WHERE app='mind' AND kind='timer') FROM lifeos_item WHERE owner='two'").Scan(&routines, &timers); e != nil {
				t.Fatal(e)
			}
			if routines+timers != 1 || (routines == 0) != (block == "routineWork") {
				t.Fatal("unexpected starts", routines, timers)
			}
			for _, trigger := range []string{"After work", "Scheduled", "Routine", "Completion"} {
				if ok, e := dailyrecords.CanScheduleFocus(a, trigger); !ok || e != nil {
					t.Fatal("unrelated focus blocked", trigger, e)
				}
			}
			for _, trigger := range []string{"After work", "Wake", "Scheduled"} {
				if ok, e := dailyrecords.AutomaticRoutinesAllowed(a, trigger); !ok || e != nil {
					t.Fatal("unrelated routine blocked", trigger, e)
				}
			}
		})
	}
}
