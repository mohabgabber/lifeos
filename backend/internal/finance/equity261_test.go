package finance

import "testing"

func TestForeignMetalAccountAndReversal(t *testing.T) {
	_, cash := equityFixture()
	cash.Currency = "KWD"
	order := EquityOpening{Name: "Gold bar", Kind: "gold", Form: "Bar", Market: "GRADED", MetalCurrency: "KWD", Purity: "21K",
		Date: "2026-01-01", AccountID: cash.ID, Quantity: "3", Price: "35.525", Commission: "0.003", Workmanship: "0.010"}
	book, err := OpenEquity(order, cash, nil, "owner", "gold", "a", tradeDay)
	if err != nil || book.Events[0].Cash != "-106.588" || book.Position.Market != "" || book.Position.Price != "35.525" {
		t.Fatal(err, book)
	}
	book = recordTrade(t, book, "b", EquityTrade{Kind: "sell", Quantity: "1", Price: "36.222"})
	if book.Position.Cost != "71.059" || book.Realized != "0.693" || book.Position.Price != "36.222" {
		t.Fatal(book)
	}
	book = recordTrade(t, book, "c", EquityTrade{Kind: "reverse", Note: "Wrong sale"})
	if book.Position.Cost != "106.588" || book.Position.Price != "35.525" || book.Position.QuoteDate != order.Date {
		t.Fatal(book)
	}
	order.MetalCurrency = "USD"
	if _, err = OpenEquity(order, cash, nil, "owner", "gold", "a", tradeDay); err == nil {
		t.Fatal("accepted mismatched settlement currency")
	}
}
