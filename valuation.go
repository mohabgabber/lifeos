package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"lifeos/internal/finance"
)

// Any published revision is matched against a fresh authorization check.
// A saved value is never a grant to see a formerly shared asset.
func (s *server) valuation(tx *sql.Tx, r *http.Request, actor, base string) (any, error) {
	ctx := r.Context()
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = "mine"
	}
	if scope != "mine" && scope != "household" {
		return nil, bad("Unknown account scope")
	}
	mode := q.Get("mode")
	if mode == "" {
		mode = "recorded"
	}
	if mode != "recorded" && mode != "corrected" {
		return nil, bad("Choose recorded or corrected history")
	}
	var earliest, now time.Time
	if err := tx.QueryRowContext(ctx, "SELECT started,clock_timestamp() FROM finance_history_start").Scan(&earliest, &now); err != nil {
		return nil, err
	}
	zone := s.zone
	if zone == nil {
		zone = time.UTC
	}
	cutoff := now
	if date := q.Get("as_of"); date != "" {
		if day, e := time.Parse(time.DateOnly, date); e == nil {
			if date > now.In(zone).Format(time.DateOnly) {
				return nil, bad("Choose a date through today")
			}
			cutoff = dayEnd(day, zone)
			if cutoff.After(now) {
				cutoff = now
			}
		} else if instant, e := time.Parse(time.RFC3339Nano, date); e == nil && !instant.After(now) {
			cutoff = instant
		} else {
			return nil, bad("Choose a past date or timestamp with an offset")
		}
	}
	if cutoff.Before(earliest) {
		return nil, bad("Account history starts on " + earliest.In(zone).Format(time.DateOnly) + ". Earlier balances are unknown.")
	}
	day := cutoff.In(zone).Format(time.DateOnly)
	v := valuationRequest{actor: actor, base: base, scope: scope, mode: mode, day: day, earliest: earliest, cutoff: cutoff, now: now}
	output, err := v.calculate(ctx, tx)
	if err != nil {
		return nil, err
	}
	if day == q.Get("as_of") && cutoff.Before(now) {
		var revision int
		err = tx.QueryRowContext(ctx, `SELECT revision FROM finance_daily_snapshots
		  WHERE member=$1 AND scope=$2 AND day=$3 AND mode=$4 AND fingerprint=$5
		  ORDER BY revision DESC LIMIT 1`, actor, scope, day, mode, v.fingerprint).Scan(&revision)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if revision > 0 {
			output["snapshotRevision"] = revision
		}
	}
	return output, nil
}

type valuationRequest struct {
	actor, base, scope, mode, day string
	earliest, cutoff, now         time.Time
	// Input IDs for internal audit. Visible account balances can include
	// private activity whose IDs must never be included in the API response.
	eventIDs          []int64
	certificateEvents []int64
	equityEvents      []int64
	view              finance.View
	rates             map[string]string
	fingerprint       string
}

func (vreq *valuationRequest) calculate(ctx context.Context, tx *sql.Tx) (map[string]any, error) {
	actor, base, scope, cutoff := vreq.actor, vreq.base, vreq.scope, vreq.cutoff
	corrected := vreq.mode == "corrected"
	known := cutoff
	if corrected {
		known = vreq.now
	}
	// The current grant AND the historical grant must permit each record.
	// Shared account balances include all flows, as in the current snapshot.
	// Corrections may revise a dated cash movement or quote. A later edit
	// of an asset's current manual price must never change its earlier value.
	rows, err := tx.QueryContext(ctx, `WITH historical AS (
  SELECT DISTINCT ON (entry) entry,body,seq FROM finance_entry_versions WHERE recorded_at<=$1
  ORDER BY entry,recorded_at DESC,seq DESC
 ), versions AS (
   SELECT * FROM historical WHERE NOT $2 OR (body->>'kind' NOT IN ('expense','income','transfer')
        AND NOT (body->>'kind'='certificate' AND coalesce(body->>'subtype','')='funded')
        AND NOT (body->>'kind' IN ('stock','gold','silver') AND coalesce(body->>'subtype','')='brokerage'))
   UNION ALL
   SELECT e.id,e.body,x.seq FROM entries e
   JOIN LATERAL (SELECT seq FROM finance_entry_versions WHERE entry=e.id ORDER BY recorded_at DESC,seq DESC LIMIT 1) x ON true
   WHERE $2 AND e.body->>'kind' IN ('expense','income','transfer')
   UNION ALL
   -- An explicit backdated account opening supplies its own starting
   -- balance. Never assume a date for an undated legacy account.
   SELECT e.id,f.body,f.seq FROM entries e
   JOIN LATERAL (SELECT seq,body FROM finance_entry_versions WHERE entry=e.id ORDER BY recorded_at,seq LIMIT 1) f ON true
   WHERE $2 AND e.body->>'kind'='account' AND f.body->>'date'<=$3
     AND NOT EXISTS(SELECT FROM historical h WHERE h.entry=e.id)
   UNION ALL
   -- Funding and cash returns must change principal on the same day.
   -- Reconstruct from signed principal events, preserving the earlier grant.
   SELECT e.id,jsonb_set(coalesce(h.body,f.body),'{amount}',to_jsonb(p.amount::text)),coalesce(h.seq,f.seq)
   FROM entries e LEFT JOIN historical h ON h.entry=e.id
   JOIN LATERAL (SELECT seq,body FROM finance_entry_versions WHERE entry=e.id ORDER BY recorded_at,seq LIMIT 1) f ON true
   JOIN LATERAL (SELECT finance_certificate_principal(e.id,$3) AS amount) p ON true
   WHERE $2 AND e.body->>'kind'='certificate' AND e.body->>'subtype'='funded' AND p.amount IS NOT NULL
   UNION ALL
   SELECT e.id,
     (p.body - 'visibility' - 'memberId') || jsonb_strip_nulls(jsonb_build_object(
       'visibility',coalesce(h.body,f.body)->>'visibility','memberId',coalesce(h.body,f.body)->>'memberId')),
     coalesce(h.seq,f.seq)
   FROM entries e LEFT JOIN historical h ON h.entry=e.id
   JOIN LATERAL (SELECT seq,body FROM finance_entry_versions WHERE entry=e.id ORDER BY recorded_at,seq LIMIT 1) f ON true
   JOIN LATERAL (SELECT finance_equity_record(e.id,$3,$4) AS body) p ON true
   WHERE $2 AND e.body->>'kind' IN ('stock','gold','silver') AND e.body->>'subtype'='brokerage' AND p.body IS NOT NULL
 )
 SELECT v.body,coalesce(e.body->>'visibility','private'),coalesce(e.body->>'memberId',''),v.seq
 FROM versions v LEFT JOIN entries e ON e.id=v.entry WHERE v.body IS NOT NULL ORDER BY v.entry`, cutoff, corrected, vreq.day, known)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []finance.Record
	var ids []string
	events := make(map[string]int64)
	for rows.Next() {
		var raw []byte
		var access, recipient string
		var seq int64
		if err = rows.Scan(&raw, &access, &recipient, &seq); err != nil {
			return nil, err
		}
		var rec finance.Record
		if err = json.Unmarshal(raw, &rec); err != nil {
			return nil, err
		}
		if rec.Date > vreq.day {
			continue
		}
		events[rec.ID] = seq
		if access != "household" && !(scope == "mine" && (rec.Owner == actor || access == "member" && recipient == actor)) {
			rec.Visibility = "private"
			rec.MemberID = ""
		}
		if rec.Market != "" {
			ids = append(ids, rec.Market+"-"+rec.Instrument().Ticker)
		}
		if rec.Currency != base {
			ids = append(ids, "FX-"+rec.Currency+"-"+base)
		}
		records = append(records, rec)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	mappings, err := equityIdentities(ctx, tx, records, cutoff, known)
	if err != nil {
		return nil, err
	}
	for _, m := range mappings {
		if m.Listing != "" {
			ids = append(ids, m.Listing)
		}
	}
	prices := map[string]finance.StockQuote{}
	versions := map[string]int64{}
	rates := map[string]string{base: "1"}
	if len(ids) > 0 {
		// Never select a later observation. Corrections change the knowledge
		// cutoff only, so today's quote cannot reprice a historical holding.
		rows, err = tx.QueryContext(ctx, `WITH latest AS (
   SELECT DISTINCT ON(listing,(quality IN ('manual','removed'))) listing,quality,close,sell,source,observed_at,id,day
   FROM finance_prices WHERE listing=ANY($1) AND basis='raw' AND observed_at<=$2 AND recorded_at<=$3
   ORDER BY listing,(quality IN ('manual','removed')),observed_at DESC,id DESC
  ) SELECT DISTINCT ON(listing) listing,close::text,source,observed_at,id,coalesce(sell::text,''),to_char(day,'YYYY-MM-DD') FROM latest WHERE quality<>'removed'
  ORDER BY listing,(quality='manual') DESC`, ids, cutoff, known)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, price, source, sell, session string
			var stamp time.Time
			var version int64
			if err = rows.Scan(&id, &price, &source, &stamp, &version, &sell, &session); err != nil {
				return nil, err
			}
			versions[id] = version
			prices[id] = finance.StockQuote{Price: price, SellPrice: sell, SessionDate: session, AsOf: stamp.UTC().Format(time.RFC3339Nano), Source: source, Status: "cached"}
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	quotes := map[finance.Instrument]finance.StockQuote{}
	for _, rec := range records {
		if rec.Currency != base {
			rates[rec.Currency] = prices["FX-"+rec.Currency+"-"+base].Price
		}
		if rec.Market != "" {
			key := rec.Instrument()
			if p, ok := prices[key.Market+"-"+key.Ticker]; ok {
				quotes[key] = p
			}
		}
	}
	overrides, err := holdingPrices(ctx, tx, records, cutoff, known)
	if err != nil {
		return nil, err
	}
	for _, m := range mappings {
		if key, ok := resolvedKey(m.Listing); ok {
			quotes[key] = prices[m.Listing]
		}
	}
	v := finance.SnapshotAtPrices(records, actor, scope, base, rates, quotes, overrides, identityQuotes(mappings, quotes))
	vreq.view, vreq.rates = v, rates
	excluded := []string{}
	inputs := map[string]int64{}
	values := map[string]string{}
	vreq.eventIDs = []int64{}
	vreq.certificateEvents = []int64{}
	vreq.equityEvents = []int64{}
	var funded, positions []string
	for _, rec := range v.Records {
		switch rec.Kind {
		case "account", "stock", "gold", "silver", "certificate":
			vreq.eventIDs = append(vreq.eventIDs, events[rec.ID])
			if rec.Kind == "certificate" && rec.Subtype == "funded" {
				funded = append(funded, rec.ID)
			}
			if rec.Subtype == "brokerage" {
				positions = append(positions, rec.ID)
			}
			if value, ok := v.Values[rec.ID]; ok {
				values[rec.ID] = value
			} else {
				excluded = append(excluded, rec.ID)
			}
			instrument := rec.Market + "-" + rec.Instrument().Ticker
			if mapping, ok := mappings[rec.ID]; ok {
				instrument = mapping.Listing
				if mapping.Seq > 0 {
					inputs["identity:"+rec.ID] = mapping.Seq
				}
				if v.StockQuotes[rec.ID].Price == "" {
					instrument = ""
				}
			}
			if _, manual := v.PriceOverrides[rec.ID]; manual {
				instrument = ""
			}
			for _, key := range []string{"FX-" + rec.Currency + "-" + base, instrument} {
				if ver, ok := versions[key]; ok {
					inputs[key] = ver
				}
			}
		}
	}
	for _, events := range []struct {
		ids    []string
		target *[]int64
		query  string
	}{
		{funded, &vreq.certificateEvents, `SELECT seq FROM finance_certificate_event WHERE certificate_id=ANY($1)`},
		{positions, &vreq.equityEvents, `SELECT seq FROM finance_equity_event WHERE position_id=ANY($1)`},
	} {
		if len(events.ids) == 0 {
			continue
		}
		rows, err := tx.QueryContext(ctx, events.query+` AND day<=$2::date AND recorded_at<=$3 ORDER BY seq`, events.ids, vreq.day, known)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var seq int64
			if err = rows.Scan(&seq); err != nil {
				return nil, err
			}
			*events.target = append(*events.target, seq)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	for _, rec := range records {
		if rec.Kind != "income" && rec.Kind != "expense" && rec.Kind != "transfer" {
			continue
		}
		_, source := v.Balances[rec.AccountID]
		_, destination := v.Balances[rec.ToID]
		if source || (rec.Kind == "transfer" && destination) {
			vreq.eventIDs = append(vreq.eventIDs, events[rec.ID])
		}
	}
	output := map[string]any{"mode": vreq.mode, "asOf": cutoff.UTC(), "earliest": vreq.earliest.UTC(), "netWorth": v.NetWorth, "currency": base, "excluded": excluded, "values": values, "balances": v.Balances, "partial": len(excluded) > 0, "priceVersions": inputs}
	if len(v.PriceOverrides) > 0 {
		versionIDs := map[string]string{}
		for id, p := range v.PriceOverrides {
			versionIDs[id] = p.ID
		}
		output["overrideVersions"] = versionIDs
	}
	hashInputs := []any{output, vreq.eventIDs}
	if len(vreq.certificateEvents) > 0 {
		hashInputs = append(hashInputs, vreq.certificateEvents)
	}
	if len(vreq.equityEvents) > 0 {
		hashInputs = append(hashInputs, map[string][]int64{"positions": vreq.equityEvents})
	}
	raw, err := json.Marshal(hashInputs)
	if err != nil {
		return nil, err
	}
	vreq.fingerprint = digest(string(raw))
	return output, nil
}
