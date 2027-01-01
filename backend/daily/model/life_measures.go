package model

import (
	"encoding/json"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/platform"
	"strings"
	"time"
)

// Only the requesting session sees these aggregates. Never copy a review,
// activity log, account or per-person scores into someone's progress record.
type LifeMeasure map[string]float64

func (m LifeMeasure) Sum(start, end string) float64 {
	var n float64
	for k, v := range m {
		if k >= start && k <= end {
			n += v
		}
	}
	return n
}

func (m LifeMeasure) Days(today string, n int) []float64 {
	v := make([]float64, n)
	for i := range v {
		v[i] = -1
		if x, ok := m[LifeShift(today, i-n+1)]; ok {
			v[i] = x
		}
	}
	return v
}

func LifeFinanceVisible(a platform.AppRequest) (bool, error) {
	if a.Restricted {
		return false, nil
	}
	lock, e := platform.FinanceLock(a.Ctx, a.Tx, a.ID, a.Session)
	if e != nil || lock.Enabled {
		return false, e
	}
	var enabled bool
	e = a.Tx.QueryRowContext(a.Ctx, "SELECT NOT EXISTS(SELECT FROM lifeos_access WHERE member=$1 AND NOT finance_enabled)", a.ID).Scan(&enabled)
	return enabled, e
}

func LifeSavings(a platform.AppRequest, now time.Time) (LifeMeasure, error) {
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	var base string
	var raw []byte
	if e := a.Tx.QueryRowContext(a.Ctx, "SELECT currency,quotes||overrides FROM household").Scan(&base, &raw); e != nil {
		return nil, e
	}
	rates := map[string]string{}
	if e := json.Unmarshal(raw, &rates); e != nil {
		return nil, e
	}
	if rates == nil {
		rates = map[string]string{}
	}
	rates[base] = "1"
	rows, e := a.Tx.QueryContext(a.Ctx, `SELECT body->>'date',body->>'kind',body->>'amount',body->>'currency' FROM entries WHERE owner=$1 AND body->>'date'>=$2 AND body->>'date'<$3 AND body->>'kind' IN ('expense','income')`, a.ID, LifeKey(first.AddDate(0, -12, 0)), LifeKey(first))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	income := map[string]decimal.Decimal{}
	spent := map[string]decimal.Decimal{}
	badRate := map[string]bool{}
	for rows.Next() {
		var date, kind, amount, unit string
		if err := rows.Scan(&date, &kind, &amount, &unit); err != nil {
			return nil, err
		}
		if len(date) != 10 {
			continue
		}
		key := date[:7]
		fx, err := decimal.NewFromString(rates[unit])
		n, valid := decimal.NewFromString(amount)
		if err != nil || valid != nil || !fx.IsPositive() {
			badRate[key] = true
			continue
		}
		if kind == "income" {
			income[key] = income[key].Add(n.Mul(fx))
		} else {
			spent[key] = spent[key].Add(n.Mul(fx))
		}
	}
	result := LifeMeasure{}
	for k, n := range income {
		if !badRate[k] && n.IsPositive() {
			result[k] = n.Sub(spent[k]).Mul(decimal.NewFromInt(100)).Div(n).InexactFloat64()
		}
	}
	return result, rows.Err()
}

type LifeStudyLink struct {
	Name, Id, App, Kind string `json:"-"`
}

func LifeStudyIndex(a platform.AppRequest, kind string, links map[string]LifeStudyLink) error {
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind=$3 AND (i.owner=$2 OR i.audience='household')", a.App, a.ID, kind)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.ReadItem(rows)
		if err != nil {
			return err
		}
		var title struct{ Title string }
		if e = json.Unmarshal(x.Data, &title); e != nil {
			return e
		}
		proof, err := platform.AppProof("daily", a.ID, "study-link", a.App+"/"+x.ID)
		if err != nil {
			return err
		}
		links["ref:"+proof] = LifeStudyLink{title.Title, x.ID, a.App, kind}
		key := "Academy · " + title.Title
		if _, exists := links[key]; exists {
			links[key] = LifeStudyLink{}
			continue
		}
		links[key] = LifeStudyLink{title.Title, x.ID, a.App, kind}
	}
	return rows.Err()
}

func ClockCategory(v TimeSegment) string {
	if v.Break {
		return "clock-break"
	}
	switch v.Activity {
	case "":
		return ""
	case "Work", "Learning", "Exercise", "Travel":
		return "clock-" + strings.ToLower(v.Activity)
	case "Break":
		return "clock-break"
	default:
		return "clock-other"
	}
}
