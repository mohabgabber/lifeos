package main

import (
	"context"
	"database/sql"
	"time"

	"lifeos/internal/finance"
)

type equityListing struct {
	Listing    string
	From       string
	SecurityID string
	Status     string
	Version    int
	Seq        int64
}

// A market and ticker alone are insufficient keys. Two records bought on
// opposite sides of a ticker reassignment can require different quotes.
func resolveEquityListings(ctx context.Context, tx *sql.Tx, records []finance.Record, day string, knownAt time.Time) (map[string]equityListing, error) {
	stocks := make([]finance.Record, 0, len(records))
	for _, r := range records {
		if r.Kind == "stock" && (r.Market == "EGX" || r.Market == "US") {
			stocks = append(stocks, r)
		}
	}
	if len(stocks) == 0 {
		return map[string]equityListing{}, nil
	}
	revisions, err := listingRevisions(ctx, tx, "", knownAt, true)
	if err != nil {
		return nil, err
	}
	return resolveListingPeriods(stocks, day, revisions), nil
}

func resolveListingPeriods(stocks []finance.Record, day string, revisions []listingRevision) map[string]equityListing {
	aliases := make(map[string][]listingRevision)
	for _, rev := range revisions {
		seen := map[string]bool{}
		for _, p := range rev.Periods {
			if seen[p.Ticker] {
				continue
			}
			seen[p.Ticker] = true
			key := rev.Market + "-" + p.Ticker
			aliases[key] = append(aliases[key], rev)
		}
	}
	resolved := make(map[string]equityListing, len(stocks))
	for _, r := range stocks {
		key := r.Market + "-" + r.Ticker
		candidates := aliases[key]
		if len(candidates) == 0 {
			// Keep existing prices for instruments with no supplied history.
			// No security, effective date or predecessor is inferred.
			resolved[r.ID] = equityListing{Listing: key, Status: "unmapped"}
			continue
		}
		result := equityListing{Status: "unresolved"}
		if listingDay(r.Date, day) {
			for _, rev := range candidates {
				found := false
				for _, period := range rev.Periods {
					if period.Ticker == r.Ticker && period.includes(r.Date) {
						found = true
						break
					}
				}
				if !found {
					continue
				}
				if result.SecurityID != "" {
					// Fail closed if a restored database contains competing identities.
					result = equityListing{Status: "unresolved"}
					break
				}
				result = equityListing{SecurityID: rev.SecurityID, Version: rev.Version, Seq: rev.Seq, Status: "delisted"}
				for _, period := range rev.Periods {
					if period.includes(day) {
						result.Listing = rev.Market + "-" + period.Ticker
						result.Status = "listed"
						result.From = period.From
						break
					}
				}
			}
		}
		resolved[r.ID] = result
	}
	return resolved
}
