package service

import (
	"context"
	"database/sql"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/finance"
	marketsmodel "lifeos/backend/markets/model"
	"time"
)

func (st *State) LoadSpending(ctx context.Context, tx *sql.Tx, zone *time.Location) error {
	st.HistoricalValues = map[string]string{}
	requested := map[marketsmodel.FxDay]bool{}
	for _, r := range st.Records {
		if r.Kind != "income" && r.Kind != "expense" && r.Kind != "transfer" {
			continue
		}
		if r.Currency == st.Currency {
			if value, ok := st.Values[r.ID]; ok {
				st.HistoricalValues[r.ID] = value
			}
		} else if len(r.Date) == 10 {
			requested[marketsmodel.FxDay{Currency: r.Currency, Day: r.Date}] = true
		}
	}
	rates, err := marketsmodel.DatedRates(ctx, tx, st.Currency, zone, requested)
	if err != nil {
		return err
	}
	scale := finance.Scale(st.Currency)
	for _, r := range st.Records {
		if r.Kind != "income" && r.Kind != "expense" && r.Kind != "transfer" {
			continue
		}
		if q, ok := rates[marketsmodel.FxDay{Currency: r.Currency, Day: r.Date}]; ok {
			amount, err := decimal.NewFromString(r.Amount)
			if err != nil {
				return err
			}
			st.HistoricalValues[r.ID] = amount.Mul(q.Rate).StringFixed(scale)
		}
	}
	st.BudgetProgress = finance.BudgetProgressFor(st.View, st.BudgetMonth, func(r finance.Record) (decimal.Decimal, bool) {
		amount, err := decimal.NewFromString(st.HistoricalValues[r.ID])
		return amount, err == nil
	})
	return nil
}
