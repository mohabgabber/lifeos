package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"lifeos/internal/finance"
	"github.com/shopspring/decimal"
)

const financeRoot = "/api/v1/finance/"

type listing struct {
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

var exchangeListings = finance.EGPListings()

// Only reference data belongs in discovery. A member's account names,
// positions and another member's watchlist are never search suggestions.
var companies = map[string]string{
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

func identify(id, base string) (listing, bool) {
	venue, symbol, ok := strings.Cut(id, "-")
	l := listing{ID: id, Venue: venue, Ticker: symbol, Name: companies[id], Kind: "stock", Zone: "Africa/Cairo", Currency: "EGP", Unit: "share", Status: "unavailable"}
	if !ok {
		return l, false
	}
	switch venue {
	case "US":
		l.Zone = "America/New_York"
		l.Currency = "USD"
	case "EGX":
		l.ISIN = exchangeListings[symbol]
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

func (s *server) marketRoutes(register func(string, endpoint)) {
	for _, path := range []string{"GET /outlook", "POST /scenarios", "GET /instruments", "GET /instruments/{id}/quote", "GET /instruments/{id}/coverage", "GET /instruments/{id}/history", "POST /instruments/{id}/import", "GET /watchlists", "PUT /watchlists/{id}", "DELETE /watchlists/{id}", "GET /valuation"} {
		method, resource, _ := strings.Cut(path, " /")
		register(method+" "+financeRoot+resource, s.marketRequest)
	}
}

func (s *server) marketRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var base string
	if err = tx.QueryRowContext(ctx, "SELECT currency FROM household FOR SHARE").Scan(&base); errors.Is(err, sql.ErrNoRows) {
		return nil, unauthenticated
	} else if err != nil {
		return nil, err
	}
	me, err := who(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	path := strings.TrimPrefix(r.URL.Path, financeRoot)
	if path == "outlook" {
		if scope := r.URL.Query().Get("scope"); scope != "" && scope != "mine" {
			return nil, forbidden
		}
		st, e := loadState(ctx, tx, r, false)
		if e != nil {
			return nil, e
		}
		records, e := fetchRecords(ctx, tx)
		if e != nil {
			return nil, e
		}
		_, loc := memberLocalTime(appRequest{ctx, tx, appSession{member: me, Session: sessionDigest(r)}})
		return financeOutlook(records, me.ID, base, st.Rates, time.Now().In(loc)), nil
	}
	if path == "scenarios" {
		return financeScenarios(r, base)
	}
	if path == "valuation" {
		return s.valuation(tx, r, me.ID, base)
	}
	if path == "performance" {
		return s.performance(tx, r, me.ID, base)
	}
	viewer := me.ID
	if r.URL.Query().Get("scope") == "household" {
		viewer = ""
		if strings.HasPrefix(path, "watchlists/") {
			return nil, forbidden
		}
	}
	if path == "instruments" || path == "watchlists" {
		return discover(tx, r, viewer, base, path == "watchlists")
	}
	l, ok := identify(r.PathValue("id"), base)
	if !ok {
		return nil, missing
	}
	if strings.HasPrefix(path, "watchlists/") {
		symbol := strings.TrimPrefix(l.ID, l.Venue+"-")
		if r.Method == "PUT" {
			if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,7199))", me.ID); err != nil {
				return nil, err
			}
			var full bool
			if err = tx.QueryRowContext(ctx, `SELECT count(*)>=100 AND NOT coalesce(bool_or(venue=$2 AND ticker=$3),false) FROM finance_watch WHERE member=$1`, me.ID, l.Venue, symbol).Scan(&full); err != nil {
				return nil, err
			}
			if full {
				return nil, bad("Remove a watchlist item before adding another (100 maximum)")
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO finance_watch(member,venue,ticker) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", me.ID, l.Venue, symbol)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM finance_watch WHERE member=$1 AND venue=$2 AND ticker=$3", me.ID, l.Venue, symbol)
		}
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		if r.Method == "PUT" {
			select {
			case s.stockWake <- struct{}{}:
			default:
			}
		}
		return done, nil
	}
	if strings.HasSuffix(path, "/import") {
		if me.Role != "owner" {
			return nil, forbidden
		}
		return importMarket(tx, r, l, me.ID)
	}
	listings := []listing{l}
	if err = latestQuotes(ctx, tx, viewer, listings); err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, "/quote") {
		return listings[0], nil
	}
	return marketHistory(tx, r, listings[0], base, strings.HasSuffix(path, "/coverage"))
}

func discover(tx *sql.Tx, r *http.Request, memberID, base string, watchOnly bool) (any, error) {
	q := r.URL.Query()
	term := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if len(term) > 160 {
		return nil, bad("Search is too long")
	}
	ids := map[string]bool{}
	if !watchOnly {
		if memberID == "" {
			for k := range globalListings {
				ids[k] = true
			}
			for k := range digitalAssets {
				ids["CRYPTO-"+k] = true
			}
		}
		for k := range companies {
			ids[k] = true
		}
		for k := range exchangeListings {
			ids["EGX-"+k] = true
		}
		for _, k := range metalGrades {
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
	items := []listing{}
	if memberID == "" {
		items, err = searchWorld(ctx, tx, term, q.Get("venue"), catalogKey(q.Get("cursor")))
		if err != nil {
			return nil, err
		}
	}
	for id := range ids {
		l, ok := identify(id, base)
		if memberID == "" {
			l, ok = marketListing(id, base)
		}
		if !ok || catalogKey(id) <= catalogKey(q.Get("cursor")) || (q.Get("venue") != "" && q.Get("venue") != l.Venue) || (q.Get("kind") != "" && q.Get("kind") != l.Kind) {
			continue
		}
		haystack := strings.ToLower(strings.Join([]string{id, l.Ticker, l.Name, l.Kind, l.Currency, l.ISIN, marketAliases[id], marketAliases[l.Kind], globalListings[id].country}, " "))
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
	if err = latestQuotes(ctx, tx, memberID, items); err != nil {
		return nil, err
	}
	result["items"] = items
	return result, nil
}

func catalogKey(id string) string {
	if id == "" {
		return ""
	}
	if companies[id] != "" || strings.HasPrefix(id, "METALS-") {
		return "0" + id
	}
	if strings.HasPrefix(id, "EGX-") {
		return "2" + id
	}
	return "1" + id
}

// Two bounded index probes per displayed listing. Headline change is from
// the previous distinct session, never the previous update in the same day.
func latestQuotes(ctx context.Context, tx *sql.Tx, memberID string, items []listing) error {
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
		var out listing
		if err = rows.Scan(&id, &out.Watched, &out.Price, &out.SellPrice, &at, &out.Source, &out.Status, &out.SessionDate, &previous); err != nil {
			return err
		}
		l := &items[index[id]]
		l.setSession(time.Now())
		l.ArchiveAllowed = archiveQuotes(l.Venue)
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
