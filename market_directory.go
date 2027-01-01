package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Resolve known exchange time zones rather than guessing them from issuer
// nationality. A company can list in several countries or trading currencies.
var venueZones = func() map[string]string {
	zones := map[string]string{
		"XNAS": "America/New_York", "XNYS": "America/New_York", "ARCX": "America/New_York", "XASE": "America/New_York", "BATS": "America/New_York", "OTCM": "America/New_York",
		"XTSX": "America/Toronto", "XCNQ": "America/Toronto", "XBUE": "America/Argentina/Buenos_Aires", "XSGO": "America/Santiago", "XLIM": "America/Lima", "XBOG": "America/Bogota",
		"XBRU": "Europe/Brussels", "XLIS": "Europe/Lisbon", "XOSL": "Europe/Oslo", "XHEL": "Europe/Helsinki", "XCSE": "Europe/Copenhagen", "XICE": "Atlantic/Reykjavik", "XDUB": "Europe/Dublin", "XWBO": "Europe/Vienna", "XWAR": "Europe/Warsaw", "XATH": "Europe/Athens", "XBUD": "Europe/Budapest", "XPRA": "Europe/Prague", "XBSE": "Europe/Bucharest", "XFRA": "Europe/Berlin", "XETR": "Europe/Berlin", "XMAD": "Europe/Madrid", "XBER": "Europe/Berlin", "XHAM": "Europe/Berlin", "XLUX": "Europe/Luxembourg", "XSTU": "Europe/Berlin", "XHAN": "Europe/Berlin", "XMUN": "Europe/Berlin", "XETI": "Europe/Berlin",
		"XJSE": "Africa/Johannesburg", "XNAI": "Africa/Nairobi", "XNSA": "Africa/Lagos", "XCAS": "Africa/Casablanca", "XCAI": "Africa/Cairo", "XTAE": "Asia/Jerusalem", "XADS": "Asia/Dubai", "DSMD": "Asia/Qatar", "XKUW": "Asia/Kuwait", "XBAH": "Asia/Bahrain", "XMUS": "Asia/Muscat", "XAMM": "Asia/Amman",
		"XKAR": "Asia/Karachi", "XBOM": "Asia/Kolkata", "XCOL": "Asia/Colombo", "XKLS": "Asia/Kuala_Lumpur", "XBKK": "Asia/Bangkok", "XIDX": "Asia/Jakarta", "XHCM": "Asia/Ho_Chi_Minh", "HSTC": "Asia/Ho_Chi_Minh", "XPHS": "Asia/Manila", "XJPN": "Asia/Tokyo", "XJPX": "Asia/Tokyo", "XNGO": "Asia/Tokyo", "ROCO": "Asia/Taipei", "XKOS": "Asia/Seoul", "XNZE": "Pacific/Auckland",
	}
	for _, l := range globalListings {
		zones[l.Venue] = l.Zone
	}
	return zones
}()
var venueFallback = map[string]string{"NASDAQ": "XNAS", "NYSE": "XNYS", "NYSE ARCA": "ARCX", "NYSE AMERICAN": "XASE", "LSE": "XLON", "TSX": "XTSE", "XETRA": "XETR", "ASX": "XASX", "BME": "XMAD", "B3": "BVMF", "SIX": "XSWX", "TADAWUL": "XSAU", "HKEX": "XHKG", "SGX": "XSES", "IDX": "XIDX", "JSE": "XJSE"}
var vendorSymbol = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9 ._&-]{0,31}$")
var vendorCurrency = regexp.MustCompile("^[A-Z]{3}$")

type worldRecord struct{ ID, Venue, Ticker, Name, Region, Currency, Zone string }

func parseDirectory(input io.Reader) (map[string]worldRecord, error) {
	var doc struct {
		Status string
		Data   []struct {
			Symbol, Name, Country, Currency, Exchange string
			MIC                                       string `json:"mic_code"`
		}
	}
	dec := json.NewDecoder(io.LimitReader(input, 64<<20))
	if dec.Decode(&doc) != nil || doc.Status != "ok" || dec.Decode(new(any)) != io.EOF {
		return nil, errMarketBackoff
	}
	items := map[string]worldRecord{}
	ambiguous := map[string]bool{}
	for _, r := range doc.Data {
		if r.MIC == "" {
			r.MIC = venueFallback[r.Exchange]
		}
		zone, ok := venueZones[r.MIC]
		if r.Currency == "GBp" {
			r.Currency = "GBX"
		}
		if !ok || !vendorSymbol.MatchString(r.Symbol) || !vendorCurrency.MatchString(r.Currency) || len(r.Name) > 350 || len(r.Country) > 100 || strings.TrimSpace(r.Name) == "" || strings.IndexFunc(r.Name+r.Country, unicode.IsControl) >= 0 {
			continue
		}
		id := r.MIC + "-" + r.Symbol
		if _, ok := globalListings[id]; ok || ambiguous[id] {
			continue
		}
		v := worldRecord{id, r.MIC, r.Symbol, r.Name, r.Country + " · " + r.MIC, r.Currency, zone}
		if old, seen := items[id]; seen && old != v {
			delete(items, id)
			ambiguous[id] = true
			continue
		}
		items[id] = v
	}
	if len(items) == 0 {
		return nil, errSeriesUnavailable
	}
	return items, nil
}
func worldEnabled() bool {
	return os.Getenv("LIFEOS_TWELVE_DATA_ARCHIVE") == "1" && os.Getenv("LIFEOS_TWELVE_DATA_KEY") != ""
}

func (s *server) renewDirectory(ctx context.Context) error {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.twelvedata.com/stocks?format=JSON", nil)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "apikey "+os.Getenv("LIFEOS_TWELVE_DATA_KEY"))
	c := http.Client{Timeout: 55 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := c.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errMarketBackoff
	}
	data, e := parseDirectory(res.Body)
	if e != nil {
		return e
	}
	if len(data) < 1000 {
		return errSeriesUnavailable
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var prior int
	if e = tx.QueryRowContext(ctx, "SELECT count FROM market_service WHERE singleton AND NOT paused").Scan(&prior); e != nil {
		return e
	}
	if len(data)*4 < prior*3 || prior > 0 && len(data) > prior*2 {
		return errSeriesUnavailable
	}
	if _, e = tx.ExecContext(ctx, "CREATE TEMP TABLE vendor_listings (LIKE market_directory) ON COMMIT DROP"); e != nil {
		return e
	}
	batch := make([]worldRecord, 0, 2000)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		b, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO vendor_listings SELECT x.*,true FROM jsonb_to_recordset($1) AS x("ID" text,"Venue" text,"Ticker" text,"Name" text,"Region" text,"Currency" text,"Zone" text)`, string(b))
		batch = batch[:0]
		return err
	}
	for _, r := range data {
		batch = append(batch, r)
		if len(batch) == cap(batch) {
			if e = flush(); e != nil {
				return e
			}
		}
	}
	if e = flush(); e != nil {
		return e
	}
	// Retire stale listings but never reassign an existing series to a different
	// currency. Leave old snapshots and historical prices intact.
	if _, e = tx.ExecContext(ctx, `INSERT INTO market_directory SELECT * FROM vendor_listings
 ON CONFLICT(id) DO UPDATE SET name=excluded.name,region=excluded.region,active=true
 WHERE market_directory.currency=excluded.currency AND (market_directory.name,market_directory.region,market_directory.active) IS DISTINCT FROM (excluded.name,excluded.region,true)`); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE market_directory d SET active=false WHERE active AND NOT EXISTS(SELECT FROM vendor_listings v WHERE v.id=d.id AND v.currency=d.currency)`); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE market_service SET refreshed=now(),count=(SELECT count(*) FROM market_directory WHERE active),venues=(SELECT coalesce(jsonb_object_agg(venue,region),'{}') FROM (SELECT venue,min(region) region FROM market_directory WHERE active GROUP BY venue) v) WHERE singleton`); e != nil {
		return e
	}
	return tx.Commit()
}

const listingColumns = `SELECT id,venue,ticker,name,currency,zone FROM market_directory `

func scanInstrument(r interface{ Scan(...any) error }) (listing, error) {
	v := listing{Kind: "stock", Unit: "share", Status: "unavailable"}
	e := r.Scan(&v.ID, &v.Venue, &v.Ticker, &v.Name, &v.Currency, &v.Zone)
	return v, e
}
func listedInstrument(a appRequest, id, base string) (listing, bool) {
	if v, ok := marketListing(id, base); ok {
		return v, true
	}
	v, e := scanInstrument(a.tx.QueryRowContext(a.ctx, listingColumns+" WHERE id=$1", id))
	return v, e == nil
}
func searchWorld(ctx context.Context, tx *sql.Tx, search, venue, cursor string) ([]listing, error) {
	if cursor >= "2" {
		return []listing{}, nil
	}
	if cursor < "1" {
		cursor = "1"
	}
	rows, e := tx.QueryContext(ctx, listingColumns+`WHERE active AND id>$1 AND ($2='' OR venue=$2) AND ($3='' OR strpos(lower(id||' '||name||' '||region||' '||currency),$3)>0) ORDER BY id LIMIT 101`, cursor[1:], venue, search)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []listing{}
	for rows.Next() {
		v, e := scanInstrument(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func marketSources(a appRequest, r *http.Request) (any, error) {
	var q struct{ Pause *bool }
	if e := decode(r, &q); e != nil {
		return nil, e
	}
	if q.Pause != nil {
		if a.Role != "owner" {
			return nil, forbidden
		}
		if _, e := a.tx.ExecContext(a.ctx, "UPDATE market_service SET paused=$1 WHERE singleton", *q.Pause); e != nil {
			return nil, e
		}
	}
	var paused bool
	var refreshed, checked, resume sql.NullTime
	var count int
	var venues []byte
	if e := a.tx.QueryRowContext(a.ctx, "SELECT paused,refreshed,checked,count,venues,resume_at FROM market_service WHERE singleton").Scan(&paused, &refreshed, &checked, &count, &venues, &resume); e != nil {
		return nil, e
	}
	out := fields{"owner": a.Role == "owner", "enabled": worldEnabled(), "crypto": os.Getenv("LIFEOS_KRAKEN_DAILY") == "1", "paused": paused, "count": count, "venues": json.RawMessage(venues)}
	if refreshed.Valid {
		out["refreshed"] = refreshed.Time
	}
	if checked.Valid && (!refreshed.Valid || checked.Time.After(refreshed.Time)) {
		out["pending"] = true
	}
	if resume.Valid && time.Now().Before(resume.Time) {
		out["backoff"] = true
	}
	return out, nil
}

func queueSeries(a appRequest, r *http.Request, base string) (any, error) {
	var q struct{ ID, Basis string }
	if e := decode(r, &q); e != nil {
		return nil, e
	}
	if !worldEnabled() || a.Role != "owner" {
		return nil, forbidden
	}
	l, ok := listedInstrument(a, q.ID, base)
	if !ok || l.Kind != "stock" || venueZones[l.Venue] == "" || q.Basis != "raw" && q.Basis != "adjusted" {
		return nil, bad("Select an active exchange listing and price basis")
	}
	if _, seed := globalListings[l.ID]; !seed {
		var active bool
		if e := a.tx.QueryRowContext(a.ctx, "SELECT active FROM market_directory WHERE id=$1", l.ID).Scan(&active); e != nil || !active {
			return nil, bad("This listing is inactive")
		}
	}
	var paused bool
	if e := a.tx.QueryRowContext(a.ctx, "SELECT paused FROM market_service WHERE singleton FOR UPDATE").Scan(&paused); e != nil {
		return nil, e
	}
	if paused {
		return nil, bad("Resume Twelve Data first")
	}
	var status string
	e := a.tx.QueryRowContext(a.ctx, `INSERT INTO market_imports(id,basis,requested) VALUES($1,$2,now())
 ON CONFLICT(id,basis) DO UPDATE SET requested=now(),due=now(),status='Queued'
 WHERE (market_imports.requested IS NULL OR market_imports.requested<now()-interval '6 hours') AND market_imports.status<>'Fetching' RETURNING status`, l.ID, q.Basis).Scan(&status)
	if e == sql.ErrNoRows {
		if e = a.tx.QueryRowContext(a.ctx, "SELECT status FROM market_imports WHERE id=$1 AND basis=$2", l.ID, q.Basis).Scan(&status); e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	}
	return fields{"status": status}, nil
}

// Reference downloads and history requests share a persistent daily request
// budget. Only the owner can request a public series. The queue is unrelated
// to watchlists, so private selections never cause network traffic.
func (s *server) worldWorker(ctx context.Context) {
	ids := []string{}
	for id := range globalListings {
		ids = append(ids, id)
	}
	if _, e := s.db.ExecContext(ctx, `INSERT INTO market_imports(id,basis) SELECT x,b FROM unnest($1::text[]) x CROSS JOIN (VALUES ('raw'),('adjusted')) v(b) ON CONFLICT DO NOTHING`, ids); e != nil {
		return
	}
	for ctx.Err() == nil {
		s.worldTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}
func (s *server) worldTick(ctx context.Context) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return
	}
	defer tx.Rollback()
	var refresh bool
	e = tx.QueryRowContext(ctx, `SELECT checked IS NULL OR checked<now()-interval '24 hours'
 FROM market_service WHERE singleton AND NOT paused AND (resume_at IS NULL OR resume_at<=now()) AND
 (last_job IS NULL OR last_job<now()-interval '14 seconds') AND (usage_date IS DISTINCT FROM current_date OR used<600)
 FOR UPDATE SKIP LOCKED`).Scan(&refresh)
	if e != nil {
		return
	}
	var id, basis string
	var l listing
	if !refresh {
		e = tx.QueryRowContext(ctx, `UPDATE market_imports SET status='Fetching',due=now()+interval '10 minutes' WHERE (id,basis)=(SELECT id,basis FROM market_imports
 WHERE due<=now() ORDER BY (status='Queued' AND requested IS NOT NULL) DESC,due,id,basis LIMIT 1) RETURNING id,basis`).Scan(&id, &basis)
		if e != nil {
			return
		}
		if seed, ok := globalListings[id]; ok {
			l = seed.listing
		} else {
			l, e = scanInstrument(tx.QueryRowContext(ctx, listingColumns+" WHERE id=$1 AND active", id))
			if e == sql.ErrNoRows {
				if _, e = tx.ExecContext(ctx, "DELETE FROM market_imports WHERE id=$1 AND basis=$2", id, basis); e == nil {
					_ = tx.Commit()
				}
				return
			}
			if e != nil {
				return
			}
		}
	}
	if _, e = tx.ExecContext(ctx, `UPDATE market_service SET last_job=now(), checked=CASE WHEN $1 THEN now() ELSE checked END,
 used=CASE WHEN usage_date=current_date THEN used+1 ELSE 1 END,usage_date=current_date WHERE singleton`, refresh); e != nil {
		return
	}
	if tx.Commit() != nil {
		return
	}
	if refresh {
		e = s.renewDirectory(ctx)
	} else {
		e = s.worldFeed(ctx, l, basis)
		status, delay := "Current", 24
		if e == errSeriesUnavailable {
			status = "Unavailable"
			delay = 48
		} else if e != nil {
			status = "Retry scheduled"
			delay = 1
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE market_imports SET status=$3,due=now()+make_interval(hours => $4),updated=CASE WHEN $3='Current' THEN now() ELSE updated END WHERE id=$1 AND basis=$2`, id, basis, status, delay)
	}
	if e != nil && e != errSeriesUnavailable {
		_, _ = s.db.ExecContext(ctx, "UPDATE market_service SET resume_at=now()+interval '1 hour' WHERE singleton")
	}
}
