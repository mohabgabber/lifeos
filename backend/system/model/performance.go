package model

import (
	"context"
	"database/sql"
	"github.com/shopspring/decimal"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"time"
)

// A period uses the close immediately before its first day and the close
// on its final day. Both are recalculated against today's access grants.
func Performance(s *platform.Server, tx *sql.Tx, r *http.Request, actor, base string) (any, error) {
	ctx := r.Context()
	q := r.URL.Query()
	scope, account := q.Get("scope"), q.Get("accountId")
	if scope == "" {
		scope = "mine"
	}
	if scope != "mine" && scope != "household" {
		return nil, platform.Bad("Choose a valid scope")
	}
	var earliest, now time.Time
	if err := tx.QueryRowContext(ctx, "SELECT started,clock_timestamp() FROM finance_history_start").Scan(&earliest, &now); err != nil {
		return nil, err
	}
	zone := s.Zone
	if zone == nil {
		zone = time.UTC
	}
	from, to := q.Get("from"), q.Get("to")
	start, e1 := time.Parse(time.DateOnly, from)
	end, e2 := time.Parse(time.DateOnly, to)
	if e1 != nil || e2 != nil || start.Year() < 1900 || from > to || to > now.In(zone).Format(time.DateOnly) {
		return nil, platform.Bad("Choose an inclusive date range through today")
	}
	result := map[string]any{"from": from, "to": to, "currency": base, "historyStart": earliest.In(zone).Format(time.DateOnly), "partial": false, "performance": []any{}}
	var first, last financemodel.ValuationRequest
	for _, bound := range []struct {
		label string
		day   time.Time
		req   *financemodel.ValuationRequest
	}{
		{"opening", start.AddDate(0, 0, -1), &first}, {"closing", end, &last},
	} {
		cutoff := syncdatamodel.DayEnd(bound.day, zone)
		if cutoff.After(now) {
			cutoff = now
		}
		if cutoff.Before(earliest) {
			result["partial"] = true
			continue
		}
		*bound.req = financemodel.ValuationRequest{Actor: actor, Base: base, Scope: scope, Mode: "corrected", Day: bound.day.Format(time.DateOnly), Earliest: earliest, Cutoff: cutoff, Now: now}
		if _, err := bound.req.Calculate(ctx, tx); err != nil {
			return nil, err
		}
		point, incomplete := composition(bound.req, account)
		result[bound.label] = point
		if incomplete {
			result["partial"] = true
		}
	}
	if last.Day == "" {
		return result, nil
	}
	if account != "" {
		if _, ok := last.View.Balances[account]; !ok {
			return nil, platform.Missing
		}
	}
	// Restrict event reads to positions already authorized at this endpoint.
	// A missing opening on a pre-existing position isn't an opening of zero.
	var ids []string
	current := map[string]finance.Record{}
	for _, p := range last.View.Records {
		if (p.Subtype == "brokerage" || p.Kind == "certificate" && p.Subtype == "funded") && includedAccount(p, account) {
			ids = append(ids, p.ID)
			current[p.ID] = p
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	flows, err := portfolioCash(ctx, tx, ids, from, to)
	if err != nil {
		return nil, err
	}
	wanted := map[marketsmodel.FxDay]bool{}
	for _, f := range flows {
		if code := current[f.id].Currency; code != base {
			wanted[marketsmodel.FxDay{Currency: code, Day: f.day}] = true
		}
	}
	rates, err := marketsmodel.DatedRates(ctx, tx, base, zone, wanted)
	if err != nil {
		return nil, err
	}
	byID := map[string][]portfolioFlow{}
	for _, f := range flows {
		byID[f.id] = append(byID[f.id], f)
	}
	items := make([]any, 0, len(ids))
	for _, id := range ids {
		item, incomplete := PeriodChange(current[id], &first, &last, byID[id], rates, from)
		if incomplete {
			result["partial"] = true
		}
		items = append(items, item)
	}
	result["performance"] = items
	return result, nil
}

func includedAccount(p finance.Record, account string) bool {
	return account == "" || p.ID == account || p.AccountID == account || p.ToID == account
}

func composition(req *financemodel.ValuationRequest, account string) (map[string]any, bool) {
	balances, allocation := map[string]string{}, map[string]string{}
	totals := map[string]decimal.Decimal{}
	missingIDs := []string{}
	total := decimal.Zero
	for _, p := range req.View.Records {
		if !includedAccount(p, account) {
			continue
		}
		switch p.Kind {
		case "account":
			balances[p.ID] = req.View.Balances[p.ID]
		case "gold", "silver", "stock", "certificate":
		default:
			continue
		}
		amount, err := decimal.NewFromString(req.View.Values[p.ID])
		if err != nil {
			missingIDs = append(missingIDs, p.ID)
			continue
		}
		totals[p.Kind] = totals[p.Kind].Add(amount)
		total = total.Add(amount)
	}
	for k, v := range totals {
		allocation[k] = v.StringFixed(finance.Scale(req.Base))
	}
	return map[string]any{"day": req.Day, "netWorth": total.StringFixed(finance.Scale(req.Base)), "excluded": missingIDs, "balances": balances, "allocation": allocation}, len(missingIDs) > 0
}

type portfolioFlow struct {
	id, day               string
	capital, distribution decimal.Decimal
}

func portfolioCash(ctx context.Context, tx *sql.Tx, ids []string, from, to string) ([]portfolioFlow, error) {
	// Gross distributions are net of any withholding or redemption penalty.
	// An undo follows the classification of the cash movement it reverses.
	rows, err := tx.QueryContext(ctx, `
 WITH flows AS (
  SELECT e.position_id AS id,e.day,
   CASE WHEN e.body->>'existing'='true' THEN -(e.body->>'costAfter')::numeric
        WHEN original.body->>'existing'='true' THEN (original.body->>'costAfter')::numeric
        ELSE (e.body->>'cash')::numeric END AS cash,
   CASE WHEN e.body->>'existing'='true' THEN (e.body->>'costAfter')::numeric
        WHEN original.body->>'existing'='true' THEN -(original.body->>'costAfter')::numeric
        WHEN coalesce(original.body->>'kind',e.body->>'kind') IN ('buy','sell')
     THEN -(e.body->>'cash')::numeric ELSE 0 END AS capital
  FROM finance_equity_event e LEFT JOIN finance_equity_event original ON original.id=e.reverses
  WHERE e.position_id=ANY($1) AND e.day BETWEEN $2 AND $3
  UNION ALL
  SELECT certificate_id,day,cash_amount,CASE WHEN kind IN ('funding','redemption','maturity') THEN principal_delta ELSE 0 END
  FROM finance_certificate_event WHERE certificate_id=ANY($1) AND day BETWEEN $2 AND $3
 ) SELECT id,to_char(day,'YYYY-MM-DD'),capital::text,(cash+capital)::text
 FROM flows WHERE capital<>0 OR cash<>0 ORDER BY id,day`, ids, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []portfolioFlow
	for rows.Next() {
		var f portfolioFlow
		if err := rows.Scan(&f.id, &f.day, &f.capital, &f.distribution); err != nil {
			return nil, err
		}
		result = append(result, f)
	}
	return result, rows.Err()
}

func PeriodChange(p finance.Record, first, last *financemodel.ValuationRequest, flows []portfolioFlow, rates map[marketsmodel.FxDay]marketsmodel.DatedQuote, from string) (map[string]any, bool) {
	scale := finance.Scale(last.Base)
	row := map[string]any{"id": p.ID, "name": p.Name, "kind": p.Kind, "partial": true}
	a, errA := decimal.NewFromString(first.View.Values[p.ID])
	if errA != nil && p.Date >= from {
		a = decimal.Zero
		errA = nil
	}
	b, errB := decimal.NewFromString(last.View.Values[p.ID])
	if errA == nil {
		row["opening"] = a.StringFixed(scale)
	}
	if errB == nil {
		row["closing"] = b.StringFixed(scale)
	}
	capital, income, native := decimal.Zero, decimal.Zero, decimal.Zero
	for _, f := range flows {
		rate := decimal.NewFromInt(1)
		if p.Currency != last.Base {
			q, ok := rates[marketsmodel.FxDay{Currency: p.Currency, Day: f.day}]
			if !ok {
				return row, true
			}
			rate = q.Rate
		}
		capital = capital.Add(f.capital.Mul(rate).Round(scale))
		income = income.Add(f.distribution.Mul(rate).Round(scale))
		native = native.Add(f.capital)
	}
	row["contributions"], row["distributions"] = capital.StringFixed(scale), income.StringFixed(scale)
	if errA != nil || errB != nil {
		return row, true
	}
	change := b.Sub(a).Sub(capital)
	price := change
	if p.Currency != last.Base {
		// Translate the opening exposure and each intervening capital flow at
		// closing FX. The residual is the change due to exchange rates alone.
		closingRate, err := decimal.NewFromString(last.Rates[p.Currency])
		if err != nil || !closingRate.IsPositive() {
			return row, true
		}
		openingNative := decimal.Zero
		if !a.IsZero() {
			openingRate, err := decimal.NewFromString(first.Rates[p.Currency])
			if err != nil || !openingRate.IsPositive() {
				return row, true
			}
			openingNative = a.DivRound(openingRate, 24)
		}
		price = b.Sub(openingNative.Add(native).Mul(closingRate).Round(scale))
	}
	row["partial"] = false
	row["priceChange"] = price.StringFixed(scale)
	row["fxChange"] = change.Sub(price).StringFixed(scale)
	row["result"] = change.Add(income).StringFixed(scale)
	return row, false
}
