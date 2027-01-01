package activity

import (
	"github.com/shopspring/decimal"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"net/http"
)

const AlertSchema = `
CREATE TABLE IF NOT EXISTS finance_alert(
 id text PRIMARY KEY,member text NOT NULL REFERENCES members(id),
 venue text NOT NULL,ticker text NOT NULL,direction text NOT NULL CHECK(direction IN ('above','below')),
 threshold numeric NOT NULL CHECK(threshold>0),enabled boolean NOT NULL,
 UNIQUE(member,venue,ticker)
);
CREATE INDEX IF NOT EXISTS finance_alert_due ON finance_alert(venue,ticker) WHERE enabled;
`

type marketAlert struct {
	ID        string `json:"id"`
	Listing   string `json:"listing"`
	Direction string `json:"direction"`
	Threshold string `json:"threshold"`
	Enabled   bool   `json:"enabled"`
	Triggered bool   `json:"triggered"`
	Price     string `json:"price,omitempty"`
	AsOf      string `json:"asOf,omitempty"`
	Source    string `json:"source,omitempty"`
}

// Alerts compare the latest stored public observation, independent of a
// position's private override. No request to a market feed runs on this path.
func Alerts(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if scope := r.URL.Query().Get("scope"); scope != "" && scope != "mine" {
		return nil, platform.Forbidden
	}
	st, err := financeservice.LoadState(ctx, tx, r, r.Method != http.MethodGet)
	if err != nil {
		return nil, err
	}
	me := st.Me.ID
	if r.Method == http.MethodGet {
		rows, err := tx.QueryContext(ctx, `SELECT id,venue||'-'||ticker,direction,threshold::text,enabled
    FROM finance_alert WHERE member=$1 ORDER BY venue,ticker`, me)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result, listings := []marketAlert{}, []marketsmodel.Listing{}
		for rows.Next() {
			var a marketAlert
			if err = rows.Scan(&a.ID, &a.Listing, &a.Direction, &a.Threshold, &a.Enabled); err != nil {
				return nil, err
			}
			l, ok := marketsmodel.Identify(a.Listing, st.Currency)
			if !ok {
				continue
			}
			result = append(result, a)
			listings = append(listings, l)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if err = marketsmodel.LatestQuotes(ctx, tx, me, listings); err != nil {
			return nil, err
		}
		for i, l := range listings {
			a := &result[i]
			a.Price, a.AsOf, a.Source = l.Price, l.AsOf, l.Source
			if !a.Enabled || l.Price == "" {
				continue
			}
			price, err := decimal.NewFromString(l.Price)
			if err != nil {
				return nil, err
			}
			target, err := decimal.NewFromString(a.Threshold)
			if err != nil {
				return nil, err
			}
			a.Triggered = (a.Direction == "above" && price.GreaterThanOrEqual(target)) || (a.Direction == "below" && price.LessThanOrEqual(target))
		}
		return map[string]any{"items": result}, nil
	}
	l, ok := marketsmodel.Identify(r.PathValue("id"), st.Currency)
	if !ok {
		return nil, platform.Missing
	}
	ticker := l.ID[len(l.Venue)+1:]
	if r.Method == http.MethodDelete {
		if _, err = tx.ExecContext(ctx, "DELETE FROM finance_alert WHERE member=$1 AND venue=$2 AND ticker=$3", me, l.Venue, ticker); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	var in struct {
		Direction string `json:"direction"`
		Threshold string `json:"threshold"`
		Enabled   *bool  `json:"enabled"`
	}
	if err = platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if in.Enabled == nil || in.Direction != "above" && in.Direction != "below" || finance.ParseRate(in.Threshold) != nil {
		return nil, platform.Bad("Choose above or below, a positive price and whether to enable this alert")
	}
	var full bool
	if err = tx.QueryRowContext(ctx, `SELECT count(*)>=100 AND NOT coalesce(bool_or(venue=$2 AND ticker=$3),false)
  FROM finance_alert WHERE member=$1`, me, l.Venue, ticker).Scan(&full); err != nil {
		return nil, err
	}
	if full {
		return nil, platform.Bad("Remove an alert before adding more than 100")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO finance_alert(id,member,venue,ticker,direction,threshold,enabled)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(member,venue,ticker) DO UPDATE
 SET direction=excluded.direction,threshold=excluded.threshold,enabled=excluded.enabled`, platform.RandomID(), me, l.Venue, ticker, in.Direction, in.Threshold, *in.Enabled)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	select {
	case s.StockWake <- struct{}{}:
	default:
	}
	return platform.Done, nil
}
