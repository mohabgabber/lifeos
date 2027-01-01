package markets

import (
	marketsmodel "lifeos/backend/markets/model"
	syncdatamodel "lifeos/backend/syncdata/model"
	"testing"
	"time"
)

func TestMarketParsing(t *testing.T) {
	comi, ok := marketsmodel.Identify("EGX-COMI", "EGP")
	if !ok || comi.ISIN == "" || comi.Currency != "EGP" {
		t.Fatal(comi)
	}
	now := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	l, _ := marketsmodel.Identify("US-AAPL", "EGP")
	for _, data := range []string{
		"\"date,close\"\n2026-03-06",
		"date,\"open,high,low,close,volume\"\n2026-03-06,2",
		"date,close\n2026-02-29,2", "date,close\n2026-12-03,2", "date,close\n2026-12-01,1e20",
		"date,close\n2026-10-11,2\n2026-10-11,3", "date,open,high,low,close,volume\n2026-05-07,1,3,2,3,4",
		"date,open,high,low,close,volume\n2026-05-07,3,4,2,3,-3",
	} {
		if _, err := marketsmodel.ParseBars(marketsmodel.BarImport{CSV: data, Source: "Test", Basis: "raw", Preview: false}, l, now); err == nil {
			t.Fatal("accepted invalid history", data)
		}
	}
	bars, err := marketsmodel.ParseBars(marketsmodel.BarImport{CSV: "date,close\n2026-03-06,12.00000001\n2026-03-09,12.00000001", Source: "Example", Basis: "raw", Preview: true}, l, now)
	if err != nil || len(bars) != 2 || bars[0].At != "2026-03-06T05:00:00Z" || bars[1].At != "2026-03-09T04:00:00Z" || bars[1].Open != "" {
		t.Fatal(bars, err)
	}
}

func TestSnapshotCalendar(t *testing.T) {
	zone, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"2026-04-23", "2026-04-24", "2026-10-29", "2026-10-30", "2026-12-31"} {
		date, _ := time.Parse(time.DateOnly, label)
		end := syncdatamodel.DayEnd(date, zone)
		if end.Format(time.DateOnly) != label || end.Add(time.Microsecond).Format(time.DateOnly) != date.AddDate(0, 0, 1).Format(time.DateOnly) {
			t.Fatalf("wrong boundary near DST %s: %v", label, end)
		}
	}
}
