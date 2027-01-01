package model

import (
	"encoding/base64"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
)

// Only sealed, member-bound references and the chosen fractions travel through
// Daily sync. Finance owns the live prices, category and transaction details.
type RecipeLink struct {
	Ref     string `json:"ref"`
	Percent int    `json:"percent"`
}

type PantryRequest struct {
	Links    []RecipeLink `json:"links"`
	Search   string       `json:"search"`
	Servings int          `json:"servings"`
}

type recipePurchase struct {
	Ref      string `json:"ref"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Date     string `json:"date"`
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
	Share    string `json:"share,omitempty"`
}

const purchaseScope = "recipe-expense/v1"

func ReadRecipeLinks(owner string, links []RecipeLink) (map[string]RecipeLink, error) {
	ids := map[string]RecipeLink{}
	if len(links) > 16 {
		return nil, platform.Bad("Select up to 16 purchases")
	}
	for _, l := range links {
		if len(l.Ref) > 450 || l.Percent < 1 || l.Percent > 100 {
			return nil, platform.Bad("Use 1 to 100 percent of a purchase")
		}
		raw, err := base64.RawURLEncoding.DecodeString(l.Ref)
		if err != nil || len(raw) < 29 {
			return nil, platform.Bad("Choose this purchase again")
		}
		id, err := platform.AppSeal("daily", owner, purchaseScope, raw, false)
		if err != nil || len(id) == 0 || len(id) > 250 || strings.ContainsRune(string(id), 0) {
			return nil, platform.Bad("Choose this purchase again")
		}
		if _, exists := ids[string(id)]; exists {
			return nil, platform.Bad("Use each purchase once")
		}
		ids[string(id)] = l
	}
	return ids, nil
}

func RecipePurchases(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in PantryRequest
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.Search) > 360 || in.Servings < 1 || in.Servings > 10000 {
		return nil, platform.Bad("Check the search and serving count")
	}
	body, err := s.AppSession(a.Ctx, a.Tx, r, "health")
	if err != nil {
		return nil, err
	}
	if body.Check() != nil {
		return nil, platform.Problem{Code: 403, Text: "Unlock Body to view ingredient costs"}
	}
	member, err := platform.Who(a.Ctx, a.Tx, r)
	if err == platform.FinanceLocked {
		status, e := platform.FinanceLock(a.Ctx, a.Tx, a.ID, a.Session)
		if e != nil {
			return nil, e
		}
		return platform.Fields{"locked": true, "needsPassword": status.NeedsPassword}, nil
	}
	if err != nil {
		return nil, err
	}
	if member.ID != a.ID {
		return nil, platform.Forbidden
	}
	linked, err := ReadRecipeLinks(a.ID, in.Links)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for id := range linked {
		ids = append(ids, id)
	}
	// Only suggest likely food purchases. A literal search can find custom categories.
	rows, err := a.Tx.QueryContext(a.Ctx, `
 SELECT id, coalesce(nullif(body->>'name',''),nullif(body->>'shop',''),body->>'category','Expense'),
 coalesce(body->>'category',''),body->>'date',body->>'currency',body->>'amount'
 FROM entries WHERE owner=$1 AND body->>'kind'='expense'
 AND body->>'date'<=$4 AND coalesce(body->>'subtype','')<>'adjustment' AND left(id,7)<>'equity_'
 AND (id=ANY($2::text[]) OR CASE WHEN $3::text='' THEN
 concat_ws(' ',body->>'name',body->>'shop',body->>'category') ~* '(grocer|food|supermarket|dining|restaurant|produce|bakery|بقال|طعام|سوبر|مطعم|غذا|خضار)'
 ELSE strpos(lower(concat_ws(' ',body->>'name',body->>'shop',body->>'category')),lower($3))>0 END)
 ORDER BY (id=ANY($2::text[])) DESC,body->>'date' DESC,id LIMIT 56`,
		a.ID, ids, strings.TrimSpace(in.Search), time.Now().In(s.Zone).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	choices := []recipePurchase{}
	selected := []recipePurchase{}
	sums := map[string]decimal.Decimal{}
	for rows.Next() {
		var id string
		var p recipePurchase
		if err = rows.Scan(&id, &p.Title, &p.Category, &p.Date, &p.Currency, &p.Amount); err != nil {
			return nil, err
		}
		value, e := decimal.NewFromString(p.Amount)
		if e != nil || !value.IsPositive() || p.Currency == "" {
			continue
		}
		if l, ok := linked[id]; ok {
			p.Ref = l.Ref
			fraction := value.Mul(decimal.NewFromInt(int64(l.Percent))).Shift(-2)
			p.Share = fraction.StringFixed(2)
			selected = append(selected, p)
			sums[p.Currency] = sums[p.Currency].Add(fraction)
		} else if len(choices) < 40 {
			sealed, e := platform.AppSeal("daily", a.ID, purchaseScope, []byte(id), true)
			if e != nil {
				return nil, e
			}
			p.Ref = base64.RawURLEncoding.EncodeToString(sealed)
			choices = append(choices, p)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	totals := map[string]platform.Fields{}
	for currency, total := range sums {
		totals[currency] = platform.Fields{"total": total.StringFixed(2), "perServing": total.DivRound(decimal.NewFromInt(int64(in.Servings)), 2).StringFixed(2)}
	}
	if err = body.Check(); err != nil {
		return nil, err
	}
	status, err := platform.FinanceLock(a.Ctx, a.Tx, a.ID, a.Session)
	if err != nil {
		return nil, err
	}
	if status.Locked {
		return platform.Fields{"locked": true, "needsPassword": status.NeedsPassword}, nil
	}
	until := time.Now().Add(3 * time.Minute)
	if t, err := time.Parse(time.RFC3339Nano, status.ExpiresAt); err == nil && t.Before(until) {
		until = t
	}
	if body.Until.Before(until) {
		until = body.Until
	}
	if a.Until.Before(until) {
		until = a.Until
	}
	return platform.Fields{"choices": choices, "selected": selected, "totals": totals, "expires": until, "missing": len(in.Links) - len(selected)}, nil
}
