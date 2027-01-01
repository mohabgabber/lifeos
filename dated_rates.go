package main

import (
	"context"
	"database/sql"
	"time"

	"lifeos/internal/finance"
	"github.com/shopspring/decimal"
)

type fxDay struct{ currency, day string }
type datedQuote struct {
	rate        decimal.Decimal
	version     int64
	source, day string
}

// Resolve one latest retained rate per distinct day and currency in one DB
// round trip. Daily imports use the stated date, observations use the household
// calendar. An override supersedes the feed until its explicit removal.
func datedRates(ctx context.Context, tx *sql.Tx, base string, zone *time.Location, requested map[fxDay]bool) (map[fxDay]datedQuote, error) {
	result := map[fxDay]datedQuote{}
	if len(requested) == 0 {
		return result, nil
	}
	currencies, days := []string{}, []string{}
	for key := range requested {
		currencies = append(currencies, key.currency)
		days = append(days, key.day)
	}
	rows, err := tx.QueryContext(ctx, `WITH wanted AS (
	 SELECT currency,day,('FX-'||currency||'-'||$3) AS listing,
	  ((day::date+1)::timestamp AT TIME ZONE $4) AS cutoff
	 FROM unnest($1::text[],$2::text[]) AS w(currency,day)
	)
	SELECT w.currency,w.day,price.close::text,price.id,price.source,price.effective::text
	FROM wanted w
	CROSS JOIN LATERAL (
	  SELECT * FROM (
	    (SELECT p.close,p.id,p.source,(p.observed_at AT TIME ZONE $4)::date AS effective, p.quality,p.observed_at
	     FROM finance_prices p WHERE p.listing=w.listing AND p.basis='raw'
	     AND p.quality IN ('manual','removed') AND p.observed_at<w.cutoff
	     ORDER BY p.observed_at DESC,p.id DESC LIMIT 1)
	    UNION ALL
	    (SELECT p.close,p.id,p.source,CASE WHEN p.quality='imported' THEN p.day ELSE (p.observed_at AT TIME ZONE $4)::date END,
	      p.quality,p.observed_at
	     FROM finance_prices p WHERE p.listing=w.listing AND p.basis='raw'
	     AND p.quality NOT IN ('manual','removed')
	     AND CASE WHEN p.quality='imported' THEN p.day<=w.day::date ELSE p.observed_at<w.cutoff END
	     ORDER BY p.observed_at DESC,p.id DESC LIMIT 1)
	  ) candidates WHERE quality<>'removed'
	  ORDER BY (quality='manual') DESC LIMIT 1
	) price`, currencies, days, base, zone.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key fxDay
		var quote datedQuote
		var raw string
		if err = rows.Scan(&key.currency, &key.day, &raw, &quote.version, &quote.source, &quote.day); err != nil {
			return nil, err
		}
		if quote.rate, err = decimal.NewFromString(raw); err != nil {
			return nil, err
		}
		result[key] = quote
	}
	return result, rows.Err()
}

func (st *state) loadSpending(ctx context.Context, tx *sql.Tx, zone *time.Location) error {
	st.HistoricalValues = map[string]string{}
	requested := map[fxDay]bool{}
	for _, r := range st.Records {
		if r.Kind != "income" && r.Kind != "expense" && r.Kind != "transfer" {
			continue
		}
		if r.Currency == st.Currency {
			if value, ok := st.Values[r.ID]; ok {
				st.HistoricalValues[r.ID] = value
			}
		} else if len(r.Date) == 10 {
			requested[fxDay{r.Currency, r.Date}] = true
		}
	}
	rates, err := datedRates(ctx, tx, st.Currency, zone, requested)
	if err != nil {
		return err
	}
	scale := finance.Scale(st.Currency)
	for _, r := range st.Records {
		if r.Kind != "income" && r.Kind != "expense" && r.Kind != "transfer" {
			continue
		}
		if q, ok := rates[fxDay{r.Currency, r.Date}]; ok {
			amount, err := decimal.NewFromString(r.Amount)
			if err != nil {
				return err
			}
			st.HistoricalValues[r.ID] = amount.Mul(q.rate).StringFixed(scale)
		}
	}
	st.BudgetProgress = finance.BudgetProgressFor(st.View, st.BudgetMonth, func(r finance.Record) (decimal.Decimal, bool) {
		amount, err := decimal.NewFromString(st.HistoricalValues[r.ID])
		return amount, err == nil
	})
	return nil
}
