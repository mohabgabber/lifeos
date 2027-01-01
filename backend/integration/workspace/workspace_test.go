package workspace

import (
	"archive/zip"
	"bytes"
	"context"
	"hash/crc32"
	dailymodel "lifeos/backend/daily/model"
	marketsmodel "lifeos/backend/markets/model"
	"lifeos/backend/packages"
	profileservice "lifeos/backend/profile/service"
	worklabmodel "lifeos/backend/worklab/model"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkspacePreservesIndependentRoutes(t *testing.T) {
	p := profileservice.Preferences{Favorites: []string{"mesh", "shield", "learning", "research", "atlas", "markets"}, AppOrder: []string{"atlas", "research", "finance", "hobbies", "shield", "mesh"}}
	q := p.WorkspaceView()
	if !slices.Equal(q.Favorites, []string{"shield", "learning", "hobbies", "markets"}) || !slices.Equal(q.AppOrder, []string{"hobbies", "learning", "finance", "shield"}) || p.Favorites[0] != "mesh" {
		t.Fatal(p, q)
	}
}

func TestPackageValidationAndRouting(t *testing.T) {
	manifest := []byte(`{"format":"lifeos","format_version":"2.0","schema":"lifeos.records/1","destination":{"app":"music","module":"podcasts"},"package_id":"testing-music","revision":1,"records":[{"id":"example-01","data":{"title":"Example"}}]}`)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, e := z.CreateRaw(&zip.FileHeader{Name: "manifest.json", CRC32: crc32.ChecksumIEEE(manifest), Method: zip.Store, CompressedSize64: uint64(len(manifest)), UncompressedSize64: uint64(len(manifest))})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write(manifest); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e = packages.ReadPackage(buf.Bytes(), "music"); e != nil {
		t.Fatal(e)
	}
	if _, e = packages.ReadPackage(buf.Bytes(), "markets"); e == nil {
		t.Fatal("cross-app package accepted")
	}
	for _, offset := range []int{0, 6, 8, 14, 18, 22, 26, 28, 30, 45} {
		v := bytes.Clone(buf.Bytes())
		v[offset] ^= 1
		if _, e = packages.ReadPackage(v, "music"); e == nil {
			t.Errorf("accepted damaged archive at %d", offset)
		}
	}
}

func TestSubscribedEventsHonorExceptions(t *testing.T) {
	feed := strings.ReplaceAll(`BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//LifeOS//EN
BEGIN:VEVENT
UID:annual
DTSTAMP:20260101T080000Z
DTSTART:20261201T080000Z
DTEND:20261201T090000Z
RRULE:FREQ=DAILY;COUNT=4
EXDATE:20261202T080000Z,20261203T080000Z
SUMMARY:Morning
END:VEVENT
END:VCALENDAR
`, "\n", "\r\n")
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	parse := func(raw string) ([]dailymodel.SubscriptionEvent, error) {
		return dailymodel.ParseSubscription(context.Background(), []byte(raw), "UTC", now)
	}
	events, err := parse(feed)
	if err != nil || len(events) != 2 || events[1].Start-events[0].Start != 3*86400000 {
		t.Fatal(events, err)
	}
	if _, err = parse(strings.Replace(feed, "FREQ=DAILY", "FREQ=SECONDLY", 1)); err == nil {
		t.Fatal("unbounded frequency")
	}
}

func TestStrategyWaitsForNextClose(t *testing.T) {
	series := []marketsmodel.HistoryPoint{{Date: "01", Close: "100"}, {Date: "02", Close: "101"}, {Date: "03", Close: "102"}, {Date: "04", Close: "200"}, {Date: "05", Close: "202"}, {Date: "06", Close: "201"}}
	spec := worklabmodel.QuantSpec{Fast: 2, Slow: 3, Cost: 10}
	r, e := worklabmodel.Crossover(series, spec)
	if e != nil {
		t.Fatal(e)
	}
	if math.Abs(r["strategy"].(float64)-100*(.999*201/200-1)) > 1e-8 || r["trades"] != 1 {
		t.Fatal(r)
	}
	repeat, e := worklabmodel.Crossover(series, spec)
	if e != nil || repeat["p05"] != r["p05"] {
		t.Fatal("simulation is not deterministic")
	}
}

func TestDigitalBarsIgnoreOpenCandle(t *testing.T) {
	raw := `{"error":[],"result":{"last":1,"XBTUSD":[[1735689600,"101","103","99","100","101","5",3],[1735776000,"99","99","99","99","99","1",1]]}}`
	parse := func(s string) ([]marketsmodel.HistoryPoint, error) {
		return marketsmodel.DigitalCandles([]byte(s), time.Unix(1735776900, 0))
	}
	rows, err := parse(raw)
	if err != nil || len(rows) != 1 || rows[0].Close != "100" {
		t.Fatal(rows, err)
	}
	if _, err = parse(strings.Replace(raw, "103", "89", 1)); err == nil {
		t.Fatal("inverted candle")
	}
}
