package model

import (
	"context"
	"database/sql"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"sort"
	"strings"
	"time"
)

const FinanceRoot = "/api/v1/finance/"

type Listing struct {
	ArchiveAllowed bool   `json:"archiveAllowed"`
	SessionState   string `json:"sessionState,omitempty"`
	SessionOpen    string `json:"sessionOpen,omitempty"`
	SessionClose   string `json:"sessionClose,omitempty"`
	ID             string `json:"id"`
	Ticker         string `json:"ticker"`
	Venue          string `json:"venue"`
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Currency       string `json:"currency"`
	Unit           string `json:"unit"`
	Zone           string `json:"zone"`
	ISIN           string `json:"isin,omitempty"`
	Watched        bool   `json:"watched"`
	Status         string `json:"status"`
	Price          string `json:"price,omitempty"`
	SellPrice      string `json:"sellPrice,omitempty"`
	AsOf           string `json:"asOf,omitempty"`
	SessionDate    string `json:"sessionDate,omitempty"`
	Source         string `json:"source,omitempty"`
	Change         string `json:"changePct,omitempty"`
}

var ExchangeListings = finance.EGPListings()

// Only reference data belongs in discovery. A member's account names,
// positions and another member's watchlist are never search suggestions.
var Companies = map[string]string{
	"US-AAPL": "Apple", "US-MSFT": "Microsoft", "US-AMZN": "Amazon", "US-GOOGL": "Alphabet", "US-META": "Meta Platforms",
	"US-NVDA": "NVIDIA", "US-BRK.B": "Berkshire Hathaway", "US-TSLA": "Tesla", "US-AMD": "Advanced Micro Devices",
	"US-INTC": "Intel", "US-IBM": "IBM", "US-JPM": "JPMorgan Chase", "US-GOOG": "Alphabet", "US-V": "Visa",
	"US-KO": "Coca-Cola", "US-PFE": "Pfizer", "US-NFLX": "Netflix", "US-ORCL": "Oracle", "US-AVGO": "Broadcom",
	"EGX-COMI": "Commercial International Bank", "EGX-TMGH": "Talaat Moustafa Group", "EGX-EAST": "Eastern Company",
	"EGX-SWDY": "Elsewedy Electric", "EGX-HRHO": "EFG Holding", "EGX-FWRY": "Fawry", "EGX-ETEL": "Telecom Egypt",
	"EGX-ABUK": "Abu Qir Fertilizers", "EGX-ORAS": "Orascom Construction", "EGX-MFPC": "Misr Fertilizers Production",
}

var marketAliases = map[string]string{
	"EGX-COMI": "CIB البنك التجاري الدولي", "EGX-TMGH": "طلعت مصطفى", "EGX-EAST": "الشرقية للدخان",
	"EGX-FWRY": "فوري", "EGX-SWDY": "السويدي", "EGX-ETEL": "المصرية للاتصالات",
	"US-AAPL": "آبل ابل", "US-MSFT": "مايكروسوفت", "US-AMZN": "أمازون", "US-TSLA": "تسلا",
	"gold": "ذهب عيار", "silver": "فضة", "fx": "عملات صرف", "stock": "أسهم سهم",
}

func Identify(id, base string) (Listing, bool) {
	venue, symbol, ok := strings.Cut(id, "-")
	l := Listing{ID: id, Venue: venue, Ticker: symbol, Name: Companies[id], Kind: "stock", Zone: "Africa/Cairo", Currency: "EGP", Unit: "share", Status: "unavailable"}
	if !ok {
		return l, false
	}
	switch venue {
	case "US":
		l.Zone = "America/New_York"
		l.Currency = "USD"
	case "EGX":
		l.ISIN = ExchangeListings[symbol]
		if l.ISIN == "" {
			return l, false
		}
	case "FX":
		code, b, ok := strings.Cut(symbol, "-")
		if !ok || b != base || code == base || !finance.ValidCurrency(code) {
			return l, false
		}
		l.Name = code + " to " + base
		l.Unit = code
		l.Ticker = code + "/" + base
		l.Currency = base
		l.Zone = "UTC"
		l.Kind = "fx"
		return l, true
	case "METALS":
		l.Unit = "gram"
		if strings.HasPrefix(symbol, "gold") {
			l.Kind = "gold"
			l.Name = "Gold " + strings.TrimPrefix(symbol, "gold")
		} else {
			l.Kind = "silver"
			l.Name = "Silver " + strings.TrimPrefix(symbol, "silver")
		}
	default:
		return l, false
	}
	if l.Name == "" {
		l.Name = symbol + " · " + venue
	}
	return l, (finance.Instrument{Market: venue, Ticker: symbol}).Valid(l.Currency)
}

func Discover(tx *sql.Tx, r *http.Request, memberID, base string, watchOnly bool) (any, error) {
	q := r.URL.Query()
	term := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if len(term) > 160 {
		return nil, platform.Bad("Search is too long")
	}
	ids := map[string]bool{}
	if !watchOnly {
		if memberID == "" {
			for k := range GlobalListings {
				ids[k] = true
			}
			for k := range DigitalAssets {
				ids["CRYPTO-"+k] = true
			}
		}
		for k := range Companies {
			ids[k] = true
		}
		for k := range ExchangeListings {
			ids["EGX-"+k] = true
		}
		for _, k := range MetalGrades {
			ids["METALS-"+k] = true
		}
		for _, code := range []string{"USD", "EGP", "EUR", "GBP", "SAR", "AED", "KWD", "JPY", "CAD", "CHF", strings.ToUpper(term)} {
			ids["FX-"+code+"-"+base] = true
		}
		// Let a member request unowned US symbols without enumerating private holdings.
		if q.Get("venue") == "US" || strings.HasPrefix(term, "us-") {
			ids["US-"+strings.ToUpper(strings.TrimPrefix(term, "us-"))] = true
		}
	}
	ctx := r.Context()
	rows, err := tx.QueryContext(ctx, `SELECT venue||'-'||ticker FROM finance_watch WHERE member=$1
 UNION SELECT DISTINCT listing FROM finance_prices WHERE NOT $2 AND (listing LIKE 'FX-%' OR quality='imported')
 UNION SELECT DISTINCT 'US-'||(body->>'ticker') FROM entries WHERE NOT $2 AND owner=$1 AND body->>'market'='US' AND body->>'kind'='stock'`, memberID, watchOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	items := []Listing{}
	if memberID == "" {
		items, err = SearchWorld(ctx, tx, term, q.Get("venue"), catalogKey(q.Get("cursor")))
		if err != nil {
			return nil, err
		}
	}
	for id := range ids {
		l, ok := Identify(id, base)
		if memberID == "" {
			l, ok = MarketListing(id, base)
		}
		if !ok || catalogKey(id) <= catalogKey(q.Get("cursor")) || (q.Get("venue") != "" && q.Get("venue") != l.Venue) || (q.Get("kind") != "" && q.Get("kind") != l.Kind) {
			continue
		}
		haystack := strings.ToLower(strings.Join([]string{id, l.Ticker, l.Name, l.Kind, l.Currency, l.ISIN, marketAliases[id], marketAliases[l.Kind], GlobalListings[id].country}, " "))
		if term == "" || strings.Contains(haystack, term) {
			items = append(items, l)
		}
	}
	sort.Slice(items, func(i, j int) bool { return catalogKey(items[i].ID) < catalogKey(items[j].ID) })
	result := map[string]any{}
	if len(items) > 100 {
		items = items[:100]
		result["nextCursor"] = items[99].ID
	}
	if err = LatestQuotes(ctx, tx, memberID, items); err != nil {
		return nil, err
	}
	result["items"] = items
	return result, nil
}

func catalogKey(id string) string {
	if id == "" {
		return ""
	}
	if Companies[id] != "" || strings.HasPrefix(id, "METALS-") {
		return "0" + id
	}
	if strings.HasPrefix(id, "EGX-") {
		return "2" + id
	}
	return "1" + id
}

// Two bounded index probes per displayed listing. Headline change is from
// the previous distinct session, never the previous update in the same day.
func LatestQuotes(ctx context.Context, tx *sql.Tx, memberID string, items []Listing) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, len(items))
	index := map[string]int{}
	for i, l := range items {
		ids[i] = l.ID
		index[l.ID] = i
	}
	rows, err := tx.QueryContext(ctx, `SELECT k,EXISTS(SELECT FROM finance_watch WHERE member=$2 AND venue||'-'||ticker=k),
  coalesce(p.close::text,''), coalesce(p.sell::text,''),p.observed_at,coalesce(p.source,''),coalesce(p.quality,'unavailable'),coalesce(p.day::text,''),
  coalesce((SELECT close::text FROM finance_prices WHERE listing=k AND basis='raw' AND day<p.day AND quality NOT IN ('removed','manual')
   ORDER BY day DESC,(quality='imported') DESC,observed_at DESC,id DESC LIMIT 1),'')
  FROM unnest($1::text[]) k LEFT JOIN LATERAL (
   SELECT * FROM finance_prices WHERE listing=k AND basis='raw' AND quality NOT IN ('removed','manual')
   ORDER BY day DESC,observed_at DESC,id DESC LIMIT 1) p ON true`, ids, memberID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, previous string
		var at sql.NullTime
		var out Listing
		if err = rows.Scan(&id, &out.Watched, &out.Price, &out.SellPrice, &at, &out.Source, &out.Status, &out.SessionDate, &previous); err != nil {
			return err
		}
		l := &items[index[id]]
		l.setSession(time.Now())
		l.ArchiveAllowed = ArchiveQuotes(l.Venue)
		l.Watched = out.Watched
		l.Price = out.Price
		l.SellPrice = out.SellPrice
		l.Source = out.Source
		l.Status = out.Status
		l.SessionDate = out.SessionDate
		if at.Valid {
			l.AsOf = at.Time.UTC().Format(time.RFC3339Nano)
			staleAfter := 24 * time.Hour
			if l.Venue == "METALS" {
				staleAfter = 8 * time.Hour
			}
			stale := time.Since(at.Time) > staleAfter
			if out.Status == "daily" || out.Status == "imported" {
				zone, err := time.LoadLocation(l.Zone)
				if err != nil {
					return err
				}
				stale = out.SessionDate < time.Now().In(zone).Format(time.DateOnly)
				if len(l.Venue) == 4 && l.Kind == "stock" {
					// Daily feeds explicitly drop today's provisional session.
					day := time.Now().In(zone).AddDate(0, 0, -1)
					off := time.Saturday
					if l.Venue == "XSAU" {
						off = time.Friday
					}
					for day.Weekday() == off || day.Weekday() == (off+1)%7 {
						day = day.AddDate(0, 0, -1)
					}
					stale = out.SessionDate < day.Format(time.DateOnly)
					l.Status = "daily"
				}
			}
			if l.Venue == "CRYPTO" {
				stale = time.Since(at.Time) > 26*time.Hour
				l.Status = "daily"
			}
			if stale {
				l.Status = "stale"
			}
			if previous != "" {
				a, _ := decimal.NewFromString(l.Price)
				b, _ := decimal.NewFromString(previous)
				if b.IsPositive() {
					l.Change = a.Sub(b).Mul(decimal.NewFromInt(100)).DivRound(b, 4).String()
				}
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return latestCachedQuotes(ctx, tx, items, ids, index)
}
