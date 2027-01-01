package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Never use a ticker supplied by a client for requests to a pricing service.
// Reference listings do not become broker instruments or ledger positions.
type globalListing struct {
	Listing
	country string
}

var GlobalListings = func() map[string]globalListing {
	out := map[string]globalListing{}
	for _, v := range []struct{ venue, market, currency, zone, names string }{
		{"XETR", "Germany Xetra", "EUR", "Europe/Berlin", "SAP:SAP|SIE:Siemens|ALV:Allianz|BMW:BMW|DTE:Deutsche Telekom|ADS:Adidas"},
		{"XPAR", "France Paris", "EUR", "Europe/Paris", "MC:LVMH|OR:L’Oréal|AIR:Airbus|TTE:TotalEnergies|BNP:BNP Paribas"},
		{"XAMS", "Netherlands Amsterdam", "EUR", "Europe/Amsterdam", "ASML:ASML|PHIA:Philips|INGA:ING|HEIA:Heineken"},
		{"XMAD", "Spain Madrid", "EUR", "Europe/Madrid", "ITX:Inditex|SAN:Banco Santander|IBE:Iberdrola|BBVA:BBVA"},
		{"XMIL", "Italy Milan", "EUR", "Europe/Rome", "ENEL:Enel|ENI:Eni|ISP:Intesa Sanpaolo|UCG:UniCredit"},
		{"XSWX", "Switzerland SIX", "CHF", "Europe/Zurich", "NESN:Nestlé|NOVN:Novartis|UBSG:UBS"},
		{"XSTO", "Sweden Stockholm", "SEK", "Europe/Stockholm", "VOLV B:Volvo B|ERIC B:Ericsson B|ATCO A:Atlas Copco A"},
		{"XLON", "United Kingdom London", "GBX", "Europe/London", "HSBA:HSBC|SHEL:Shell|AZN:AstraZeneca|ULVR:Unilever|VOD:Vodafone|RIO:Rio Tinto"},
		{"XTSE", "Canada Toronto", "CAD", "America/Toronto", "SHOP:Shopify|RY:Royal Bank of Canada|TD:Toronto-Dominion Bank|ENB:Enbridge|CNR:Canadian National Railway"},
		{"BVMF", "Brazil São Paulo", "BRL", "America/Sao_Paulo", "VALE3:Vale|PETR4:Petrobras|ITUB4:Itaú Unibanco|ABEV3:Ambev"},
		{"XMEX", "Mexico", "MXN", "America/Mexico_City", "WALMEX:Walmart de México|AMXB:América Móvil"},
		{"XTKS", "Japan Tokyo", "JPY", "Asia/Tokyo", "7203:Toyota|6758:Sony|7974:Nintendo|9984:SoftBank Group|8306:Mitsubishi UFJ|6861:Keyence"},
		{"XHKG", "Hong Kong", "HKD", "Asia/Hong_Kong", "0700:Tencent|9988:Alibaba|1810:Xiaomi|3690:Meituan|1299:AIA"},
		{"XSHG", "China Shanghai", "CNY", "Asia/Shanghai", "600519:Kweichow Moutai|601318:Ping An|601398:ICBC"},
		{"XSHE", "China Shenzhen", "CNY", "Asia/Shanghai", "300750:CATL|002594:BYD|000333:Midea Group"},
		{"XTAI", "Taiwan Taipei", "TWD", "Asia/Taipei", "2330:TSMC|2317:Hon Hai|2454:MediaTek"},
		{"XKRX", "South Korea Seoul", "KRW", "Asia/Seoul", "005930:Samsung Electronics|000660:SK Hynix|005380:Hyundai Motor"},
		{"XNSE", "India Mumbai", "INR", "Asia/Kolkata", "RELIANCE:Reliance Industries|TCS:Tata Consultancy Services|INFY:Infosys|HDFCBANK:HDFC Bank|ITC:ITC"},
		{"XSES", "Singapore", "SGD", "Asia/Singapore", "D05:DBS Group|O39:OCBC|Z74:Singtel"},
		{"XASX", "Australia Sydney", "AUD", "Australia/Sydney", "BHP:BHP Group|CBA:Commonwealth Bank|CSL:CSL|WES:Wesfarmers"},
		{"XSAU", "Saudi Arabia Tadawul", "SAR", "Asia/Riyadh", "2222:Saudi Aramco|1120:Al Rajhi Bank|2010:SABIC|7010:STC"},
		{"XDFM", "United Arab Emirates Dubai", "AED", "Asia/Dubai", "EMAAR:Emaar Properties|EMIRATESNBD:Emirates NBD|DEWA:Dubai Electricity and Water"},
		{"XIST", "Türkiye Istanbul", "TRY", "Europe/Istanbul", "THYAO:Turkish Airlines|BIMAS:BİM|GARAN:Garanti BBVA"},
	} {
		for _, n := range strings.Split(v.names, "|") {
			t, name, _ := strings.Cut(n, ":")
			id := v.venue + "-" + t
			out[id] = globalListing{Listing{ID: id, Venue: v.venue, Ticker: t, Name: name, Kind: "stock", Currency: v.currency, Zone: v.zone, Unit: "share", Status: "unavailable"}, v.market}
		}
	}
	return out
}()

var errSeriesUnavailable = errors.New("market series unavailable")

var errMarketBackoff = errors.New("pause market provider")

// Twelve Data returns exchange dates. Explicitly distinguish pence from pounds,
// skip today's provisional observation and reject payloads for another listing.
func WorldCandles(raw []byte, l Listing, basis string, now time.Time) ([]HistoryPoint, error) {
	var resp struct {
		Status string
		Code   int
		Meta   struct {
			Symbol, Currency, Interval string
			MIC                        string `json:"mic_code"`
		}
		Values []struct{ Datetime, Open, High, Low, Close, Volume string }
	}
	if json.Unmarshal(raw, &resp) != nil {
		return nil, errSeriesUnavailable
	}
	if resp.Code == 429 || resp.Code == 401 {
		return nil, errMarketBackoff
	}
	if resp.Status != "ok" || resp.Meta.MIC != l.Venue || resp.Meta.Symbol != l.Ticker || resp.Meta.Interval != "1day" ||
		!(resp.Meta.Currency == l.Currency || l.Currency == "GBX" && resp.Meta.Currency == "GBp") || len(resp.Values) == 0 || len(resp.Values) > 5000 {
		return nil, errSeriesUnavailable
	}
	loc, e := time.LoadLocation(l.Zone)
	if e != nil {
		return nil, e
	}
	today := now.In(loc).Format(time.DateOnly)
	csv := strings.Builder{}
	csv.WriteString("date,open,high,low,close,volume\n")
	last := ""
	for _, v := range resp.Values {
		if !MarketDate(v.Datetime) || v.Datetime > today || last != "" && v.Datetime >= last {
			return nil, errSeriesUnavailable
		}
		last = v.Datetime
		if last == today {
			continue
		}
		if whole, decimal, ok := strings.Cut(v.Volume, "."); ok && whole != "" && decimal != "" && strings.Trim(decimal, "0") == "" {
			v.Volume = whole
		}
		for _, field := range []string{v.Open, v.High, v.Low, v.Close, v.Volume} {
			if len(field) > 36 || strings.Trim(field, "0123456789.") != "" {
				return nil, errSeriesUnavailable
			}
		}
		csv.WriteString(strings.Join([]string{last, v.Open, v.High, v.Low, v.Close, v.Volume}, ",") + "\n")
	}
	rows, e := ParseBars(BarImport{CSV: csv.String(), Basis: basis, Source: "Twelve Data"}, l, now)
	if e != nil {
		return nil, errSeriesUnavailable
	}
	return rows, nil
}

// Opt-in only for operators entitled to archive this data. Both adjustments
// are refreshed at full depth, since splits can change every earlier bar.
func worldFeed(s *platform.Server, ctx context.Context, l Listing, basis string) error {
	adjust := "none"
	if basis == "adjusted" {
		adjust = "all"
	}
	q := url.Values{"symbol": {l.Ticker}, "mic_code": {l.Venue}, "interval": {"1day"}, "outputsize": {"5000"}, "adjust": {adjust}, "order": {"desc"}, "dp": {"8"}}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.twelvedata.com/time_series?"+q.Encode(), nil)
	if e != nil {
		return errMarketBackoff
	}
	req.Header.Set("Authorization", "apikey "+os.Getenv("LIFEOS_TWELVE_DATA_KEY"))
	client := http.Client{Timeout: 16 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return errMarketBackoff
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode == 401 || res.StatusCode >= 500 {
		return errMarketBackoff
	}
	if res.StatusCode != 200 {
		return errSeriesUnavailable
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 3<<20))
	if e != nil {
		return errSeriesUnavailable
	}
	bars, e := WorldCandles(raw, l, basis, time.Now())
	if e != nil {
		return e
	}
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, `SELECT retain_price($1,$2,$3,x.at::timestamptz,x.date::date,'imported',x.close::numeric,NULL,x.open::numeric,x.high::numeric,x.low::numeric,x.volume::numeric) FROM jsonb_to_recordset($4::jsonb) AS x(at text,date text,close text,open text,high text,low text,volume text)`, l.ID, "Twelve Data · "+adjust, basis, asBarJSON(bars))
	if e != nil {
		return e
	}
	return tx.Commit()
}
