package finance

import "github.com/shopspring/decimal"

// View is safe to send to the specified member. API handlers should derive
// download access, exports and reports from Records in this view.
type View struct {
	BaseCurrency   string                  `json:"-"`
	Records        []Record                `json:"records"`
	Balances       map[string]string       `json:"balances"`
	Values         map[string]string       `json:"values"`
	NetWorth       string                  `json:"netWorth"`
	StockQuotes    map[string]StockQuote   `json:"stockQuotes"`
	MetalValues    map[string]MetalValue   `json:"metalValues,omitempty"`
	PriceOverrides map[string]HoldingPrice `json:"priceOverrides,omitempty"`
}

func visible(r Record, userID, scope string) bool {
	if userID == "" {
		return false
	}
	if scope == "household" {
		return r.Visibility == "household"
	}
	return r.Owner == userID || r.Visibility == "household" || (r.Visibility == "member" && r.MemberID == userID)
}

func accessible(r Record, userID, scope string, accounts map[string]Record) bool {
	if !visible(r, userID, scope) {
		return false
	}
	// Protect both sides even for a restored record with outdated visibility.
	for _, key := range []string{r.AccountID, r.ToID} {
		if key == "" {
			continue
		}
		account, ok := accounts[key]
		if !ok || account.Owner != r.Owner || !visible(account, userID, scope) {
			return false
		}
	}
	return true
}

// Snapshot values current holdings using base units per native currency unit.
// A missing quote leaves the value absent, never equal to the native amount.
func Snapshot(records []Record, userID, scope, base string, rates map[string]string) View {
	return SnapshotWithQuotes(records, userID, scope, base, rates, nil)
}

// Quotes enter the response only after the record passes the same visibility
// checks as every other asset. The record retains its original manual price.
func SnapshotWithQuotes(records []Record, userID, scope, base string, rates map[string]string, quotes map[Instrument]StockQuote) View {
	return SnapshotAtPrices(records, userID, scope, base, rates, quotes, nil, nil)
}

type HoldingPrice struct {
	ID          string `json:"id"`
	Price       string `json:"price"`
	Reason      string `json:"reason"`
	Author      string `json:"author"`
	EffectiveAt string `json:"effectiveAt"`
	ExpiresAt   string `json:"expiresAt,omitempty"`
	Identity    string `json:"-"`
}

// Prevent an override on an old symbol, purity or currency from pricing
// the replacement holding if its owner changes the tracked instrument.
func (r Record) PriceIdentity() string {
	return r.Kind + "|" + r.Currency + "|" + r.Market + "|" + r.Ticker + "|" + r.Purity
}

func SnapshotAtPrices(records []Record, userID, scope, base string, rates map[string]string, quotes map[Instrument]StockQuote, overrides map[string]HoldingPrice, listings map[string]StockQuote) View {
	v := View{StockQuotes: map[string]StockQuote{}, BaseCurrency: base, Records: []Record{}, Balances: map[string]string{}, Values: map[string]string{}}
	v.MetalValues = map[string]MetalValue{}
	v.PriceOverrides = map[string]HoldingPrice{}
	accounts := make(map[string]Record)
	recurringIDs := map[string]bool{}
	balances := make(map[string]decimal.Decimal)

	// A member sharing an account shares its actual balance. Individual private
	// transactions still affect that balance without revealing their details.
	for _, r := range records {
		if r.Kind == "recurring" {
			recurringIDs[r.ID] = true
		}
		if r.Kind == "account" && visible(r, userID, scope) {
			accounts[r.ID] = r
			balances[r.ID] = value(r.Amount)
		}
	}
	for _, r := range records {
		switch r.Kind {
		case "income", "expense", "transfer":
			if acc, ok := accounts[r.AccountID]; ok && acc.Owner == r.Owner {
				amount := value(r.Amount)
				if r.Kind != "income" {
					amount = amount.Neg()
				}
				balances[r.AccountID] = balances[r.AccountID].Add(amount)
			}
			if r.Kind == "transfer" {
				if dest, ok := accounts[r.ToID]; ok && dest.Owner == r.Owner {
					balances[r.ToID] = balances[r.ToID].Add(value(r.ToAmount))
				}
			}
		}
	}

	baseScale := Scale(base)
	total := decimal.Zero
	fx := map[string]decimal.Decimal{base: decimal.NewFromInt(1)}
	for _, r := range records {
		if !accessible(r, userID, scope, accounts) {
			continue
		}
		if r.SourceID != "" && recurringIDs[r.SourceID] {
			r.RecurringOrigin = true
		}
		if r.Owner != userID {
			// A recipient of an individual transaction need not know the ID
			// of the recurring rule it came from.
			r.SourceID = ""
		}
		v.Records = append(v.Records, r)
		var native decimal.Decimal
		var asset bool
		switch r.Kind {
		case "account":
			native = balances[r.ID]
			asset = true
			v.Balances[r.ID] = native.StringFixed(Scale(r.Currency))
		case "gold", "silver", "stock":
			if r.Subtype == "brokerage" && value(r.Quantity).IsZero() {
				v.Values[r.ID] = decimal.Zero.StringFixed(baseScale)
				continue
			}
			q, mapped := listings[r.ID]
			if override, ok := overrides[r.ID]; ok && override.Identity == r.PriceIdentity() && override.Author == r.Owner {
				q.Price, q.SellPrice, q.Status, q.Source, q.AsOf = override.Price, "", "manual", "Manual override", override.EffectiveAt
				if r.Owner != userID {
					override.Reason = ""
				}
				v.PriceOverrides[r.ID] = override
				v.StockQuotes[r.ID] = q
			} else if r.Market != "" {
				if !mapped {
					q = quotes[r.Instrument()]
				}
				if q.Status == "" {
					q.Status = "pending"
				}
				v.StockQuotes[r.ID] = q
			}
			if r.Kind == "stock" {
				price := r.Price
				if q.Price != "" {
					price = q.Price
				}
				if price == "" {
					continue
				}
				native = value(r.Quantity).Mul(value(price))
			} else {
				detail, amount, ok := r.metalValue(q)
				v.MetalValues[r.ID] = detail
				if !ok {
					continue
				}
				native = amount
			}
			asset = true
		case "certificate":
			native = value(r.Amount)
			asset = true
		case "recurring":
			if r.nextAmount() == "" {
				continue
			}
			native = value(r.nextAmount())
		default:
			native = value(r.Amount)
		}
		rate, ok := fx[r.Currency]
		if !ok {
			rate, _ = number(rates[r.Currency], 12)
			fx[r.Currency] = rate
		}
		if !rate.IsPositive() {
			continue
		}
		converted := native.Mul(rate).Round(baseScale)
		v.Values[r.ID] = converted.StringFixed(baseScale)
		if asset {
			total = total.Add(converted)
		}
	}
	v.NetWorth = total.StringFixed(baseScale)
	return v
}
