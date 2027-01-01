package model

import (
	"context"
	"database/sql"
	"github.com/shopspring/decimal"
	"time"
)

type FxDay struct {
	Currency, Day string `json:"-"`
}

type DatedQuote struct {
	Rate        decimal.Decimal `json:"-"`
	version     int64
	source, day string
}

// Resolve one latest retained rate per distinct day and currency in one DB
// round trip. Daily imports use the stated date, observations use the household
// calendar. An override supersedes the feed until its explicit removal.
func DatedRates(ctx context.Context, tx *sql.Tx, base string, zone *time.Location, requested map[FxDay]bool) (map[FxDay]DatedQuote, error) {
	result := map[FxDay]DatedQuote{}
	if len(requested) == 0 {
		return result, nil
	}
	currencies, days := []string{}, []string{}
	for key := range requested {
		currencies = append(currencies, key.Currency)
		days = append(days, key.Day)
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
		var key FxDay
		var quote DatedQuote
		var raw string
		if err = rows.Scan(&key.Currency, &key.Day, &raw, &quote.version, &quote.source, &quote.day); err != nil {
			return nil, err
		}
		if quote.Rate, err = decimal.NewFromString(raw); err != nil {
			return nil, err
		}
		result[key] = quote
	}
	return result, rows.Err()
}
