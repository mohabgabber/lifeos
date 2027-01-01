package main

import (
	"encoding/base64"
	"encoding/json"
	"github.com/shopspring/decimal"
	"net/http"
	"strings"
	"time"
)

// Only sealed, member-bound references and the chosen fractions travel through
// Daily sync. Finance owns the live prices, category and transaction details.
type recipeLink struct {
	Ref     string `json:"ref"`
	Percent int    `json:"percent"`
}
type pantryRequest struct {
	Links    []recipeLink `json:"links"`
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

func readRecipeLinks(owner string, links []recipeLink) (map[string]recipeLink, error) {
	ids := map[string]recipeLink{}
	if len(links) > 16 {
		return nil, bad("Select up to 16 purchases")
	}
	for _, l := range links {
		if len(l.Ref) > 450 || l.Percent < 1 || l.Percent > 100 {
			return nil, bad("Use 1 to 100 percent of a purchase")
		}
		raw, err := base64.RawURLEncoding.DecodeString(l.Ref)
		if err != nil || len(raw) < 29 {
			return nil, bad("Choose this purchase again")
		}
		id, err := appSeal("daily", owner, purchaseScope, raw, false)
		if err != nil || len(id) == 0 || len(id) > 250 || strings.ContainsRune(string(id), 0) {
			return nil, bad("Choose this purchase again")
		}
		if _, exists := ids[string(id)]; exists {
			return nil, bad("Use each purchase once")
		}
		ids[string(id)] = l
	}
	return ids, nil
}

func validateRecipeLinks(owner string, v dailyRecord) error {
	raw := v.Options["purchases"]
	if raw == "" {
		return nil
	}
	var links []recipeLink
	if v.Kind != "recipe" || len(raw) > 9200 || json.Unmarshal([]byte(raw), &links) != nil {
		return bad("Check the recipe links")
	}
	_, err := readRecipeLinks(owner, links)
	return err
}

func (s *server) recipePurchases(a appRequest, r *http.Request) (any, error) {
	var in pantryRequest
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.Search) > 360 || in.Servings < 1 || in.Servings > 10000 {
		return nil, bad("Check the search and serving count")
	}
	body, err := s.appSession(a.ctx, a.tx, r, "health")
	if err != nil {
		return nil, err
	}
	if body.check() != nil {
		return nil, problem{403, "Unlock Body to view ingredient costs"}
	}
	member, err := who(a.ctx, a.tx, r)
	if err == financeLocked {
		status, e := financeLock(a.ctx, a.tx, a.ID, a.Session)
		if e != nil {
			return nil, e
		}
		return fields{"locked": true, "needsPassword": status.NeedsPassword}, nil
	}
	if err != nil {
		return nil, err
	}
	if member.ID != a.ID {
		return nil, forbidden
	}
	linked, err := readRecipeLinks(a.ID, in.Links)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for id := range linked {
		ids = append(ids, id)
	}
	// Only suggest likely food purchases. A literal search can find custom categories.
	rows, err := a.tx.QueryContext(a.ctx, `
 SELECT id, coalesce(nullif(body->>'name',''),nullif(body->>'shop',''),body->>'category','Expense'),
 coalesce(body->>'category',''),body->>'date',body->>'currency',body->>'amount'
 FROM entries WHERE owner=$1 AND body->>'kind'='expense'
 AND body->>'date'<=$4 AND coalesce(body->>'subtype','')<>'adjustment' AND left(id,7)<>'equity_'
 AND (id=ANY($2::text[]) OR CASE WHEN $3::text='' THEN
 concat_ws(' ',body->>'name',body->>'shop',body->>'category') ~* '(grocer|food|supermarket|dining|restaurant|produce|bakery|بقال|طعام|سوبر|مطعم|غذا|خضار)'
 ELSE strpos(lower(concat_ws(' ',body->>'name',body->>'shop',body->>'category')),lower($3))>0 END)
 ORDER BY (id=ANY($2::text[])) DESC,body->>'date' DESC,id LIMIT 56`,
		a.ID, ids, strings.TrimSpace(in.Search), time.Now().In(s.zone).Format(time.DateOnly))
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
			sealed, e := appSeal("daily", a.ID, purchaseScope, []byte(id), true)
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
	totals := map[string]fields{}
	for currency, total := range sums {
		totals[currency] = fields{"total": total.StringFixed(2), "perServing": total.DivRound(decimal.NewFromInt(int64(in.Servings)), 2).StringFixed(2)}
	}
	if err = body.check(); err != nil {
		return nil, err
	}
	status, err := financeLock(a.ctx, a.tx, a.ID, a.Session)
	if err != nil {
		return nil, err
	}
	if status.Locked {
		return fields{"locked": true, "needsPassword": status.NeedsPassword}, nil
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
	return fields{"choices": choices, "selected": selected, "totals": totals, "expires": until, "missing": len(in.Links) - len(selected)}, nil
}
