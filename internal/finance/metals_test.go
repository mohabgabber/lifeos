package finance

import "testing"

func TestMetalInstruments(t *testing.T) {
	for _, tc := range []struct{ kind, purity, want string }{
		{"gold", "18K", "gold18K"},
		{"gold", " 21k ", "gold21K"},
		{"gold", "21", "gold21K"},
		{"gold", "24", "gold24K"},
		{"silver", "925", "silver925"},
		{"silver", "999", "silver999"},
	} {
		items := add(t, nil, "metal", Record{
			Name: "Jewellery", Kind: tc.kind, Market: "METALS", Purity: tc.purity,
			Currency: "EGP", Quantity: "2", Date: "2026-12-13", Ticker: "AAPL",
		})
		item := items[0]
		if item.Purity != tc.want[len(tc.kind):] || item.Ticker != "" || item.Price != "" || item.Instrument() != (Instrument{"METALS", tc.want}) {
			t.Fatalf("incorrect normalization of %+v: %+v", tc, item)
		}
		if !item.Instrument().Valid("EGP") || item.Instrument().Valid("USD") {
			t.Fatalf("incorrect denomination of %+v", item)
		}
	}
	for _, tc := range []struct{ kind, purity, market, currency, price string }{
		{"gold", "22K", "METALS", "EGP", "5000"},
		{"gold", "21K", "METALS", "USD", "100"},
		{"silver", "925K", "METALS", "EGP", ""},
		{"silver", "999", "EGX", "EGP", ""},
		{"gold", "999", "METALS", "EGP", ""},
		{"silver", "21K", "METALS", "EGP", ""},
		{"silver", "999", "METALS", "EGP", "0"},
		{"gold", "21K", "", "EGP", ""},
		{"stock", "", "METALS", "EGP", "100"},
	} {
		_, err := Mutate(nil, "owner", "EGP", "POST", "test", Record{
			Name: "Invalid", Kind: tc.kind, Market: tc.market, Purity: tc.purity, Currency: tc.currency, Price: tc.price,
			Quantity: "1", Date: "2026-12-13", Ticker: "gold18K",
		}, nil)
		if err == nil {
			t.Errorf("accepted invalid holding %+v", tc)
		}
	}
}

func TestMetalPricingAndSharing(t *testing.T) {
	rows := add(t, nil, "ring", Record{Name: "Ring", Kind: "gold", Market: "METALS", Purity: "21K", Quantity: "1.25", Price: "4000", Date: "2026-01-01", Visibility: "private"})
	rows = add(t, rows, "chain", Record{Name: "Chain", Kind: "silver", Market: "METALS", Purity: "925", Quantity: "0.5", Date: "2026-01-01", Visibility: "household"})
	quotes := map[Instrument]StockQuote{
		{"METALS", "gold21K"}:   {Status: "quoted", Price: "5800.01", SellPrice: "5910"},
		{"METALS", "silver925"}: {Status: "cached", Price: "73.25", SellPrice: "76"},
		{"METALS", "gold24K"}:   {Status: "quoted", Price: "6700", SellPrice: "6800"},
	}
	v := SnapshotWithQuotes(rows, "owner", "mine", "EGP", nil, quotes)
	if v.NetWorth != "7286.64" || v.Values["ring"] != "7250.01" || v.Values["chain"] != "36.63" || v.StockQuotes["ring"].SellPrice != "5910" || v.Records[0].Price != "4000" {
		t.Fatalf("expected each grade's dealer buy price and unchanged fallback: %+v", v)
	}
	for _, scope := range []string{"mine", "household"} {
		shared := SnapshotWithQuotes(rows, "member", scope, "EGP", nil, quotes)
		if shared.NetWorth != "36.63" || len(shared.StockQuotes) != 1 || shared.StockQuotes["chain"].Status != "cached" {
			t.Fatalf("private quote exposed or cached quote missing: %+v", shared)
		}
	}
	foreign := SnapshotWithQuotes(rows, "owner", "mine", "USD", map[string]string{"EGP": "0.02"}, quotes)
	if foreign.NetWorth != "145.73" {
		t.Fatalf("wrong conversion: %+v", foreign)
	}
	missingFX := SnapshotWithQuotes(rows, "owner", "mine", "USD", nil, quotes)
	if len(missingFX.Values) != 0 || len(missingFX.StockQuotes) != 2 {
		t.Fatalf("missing FX: %+v", missingFX)
	}
	offline := SnapshotWithQuotes(rows, "owner", "mine", "EGP", nil, map[Instrument]StockQuote{
		{"METALS", "silver925"}: {Status: "unavailable", SellPrice: "76"},
	})
	if offline.NetWorth != "5000.00" || offline.Values["chain"] != "" || offline.StockQuotes["ring"].Status != "pending" {
		t.Fatalf("wrong fallback or unpriced holding: %+v", offline)
	}
	manual := rows[0]
	manual.Market = ""
	manual.Purity = "22K"
	rows, err := Mutate(rows, "owner", "EGP", "PUT", "ring", manual, nil)
	if err != nil {
		t.Fatal(err)
	}
	v = SnapshotWithQuotes(rows, "owner", "mine", "EGP", nil, quotes)
	if v.Values["ring"] != "5000.00" || len(v.StockQuotes) != 1 || rows[0].Purity != "22K" {
		t.Fatalf("manual pricing changed: %+v", v)
	}
}
