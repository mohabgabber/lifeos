package finance

import (
	"errors"
	"strings"

	"github.com/shopspring/decimal"
)

// NIST Handbook 133, Appendix E. The quote is for one pure troy ounce.
var troyGrams = decimal.RequireFromString("31.1034768")

func (r *Record) prepareMetal(in *Record) error {
	if in.Weight != "" {
		w, err := positive("weight", in.Weight, 8)
		if err != nil {
			return err
		}
		r.Weight = w
		r.WeightUnit = in.WeightUnit
		grams := value(w)
		switch r.WeightUnit {
		case "", "g":
			r.WeightUnit = "g"
		case "kg":
			grams = grams.Mul(decimal.NewFromInt(1000))
		case "ozt":
			grams = grams.Mul(troyGrams)
		default:
			return errors.New("choose grams, kilograms or troy ounces")
		}
		// Quantity stays compatible with older clients. Keep the original
		// measurement to avoid rounding the valuation of fractional ounces.
		converted := grams.Round(8)
		if in.Quantity != "" {
			old, err := number(in.Quantity, 8)
			if err != nil || !old.Equal(converted) {
				return errors.New("update the original weight unit and amount together")
			}
		}
		in.Quantity = converted.String()
	}
	if !ValidLabel(in.Provider, 120) {
		return errors.New("use a single line for the metal provider")
	}
	r.Provider = strings.TrimSpace(in.Provider)
	if in.QuoteDate != "" && !validDate(in.QuoteDate) {
		return errors.New("enter a valid price date")
	}
	r.QuoteDate = in.QuoteDate
	r.MetalBasis = in.MetalBasis
	if r.MetalBasis != "" && r.MetalBasis != "liquidation" && r.MetalBasis != "reference" {
		return errors.New("choose liquidation or reference value")
	}
	var err error
	for _, amt := range []struct {
		label, raw string
		out        *string
	}{
		{"acquisition fees", in.AcquisitionFees, &r.AcquisitionFees}, {"workmanship", in.Workmanship, &r.Workmanship}, {"resale deduction", in.ResaleDeduction, &r.ResaleDeduction},
	} {
		if amt.raw != "" {
			*amt.out, err = nonnegative(amt.label, amt.raw, Scale(r.Currency))
			if err != nil {
				return err
			}
		}
	}
	if in.ReferencePrice != "" {
		r.ReferencePrice, err = positive("reference price", in.ReferencePrice, 8)
		if err != nil {
			return err
		}
	}
	r.MetalPriceType = in.MetalPriceType
	switch r.MetalPriceType {
	case "": // Compatible with previously tracked holdings.
	case "manual":
		if in.Market != "" {
			return errors.New("manual prices cannot use a live feed")
		}
	case "dealer":
		if in.Market != "METALS" {
			return errors.New("choose an Egyptian dealer listing")
		}
	case "spot":
		if in.Market != "" {
			return errors.New("use the pure spot price without a dealer feed")
		}
		r.SpotPrice, err = positive("pure spot price", in.SpotPrice, 8)
		if err != nil {
			return err
		}
		k := strings.ToUpper(strings.TrimSpace(in.Purity))
		purity, err := number(strings.TrimSpace(strings.TrimSuffix(k, "K")), 4)
		if err != nil || !purity.IsPositive() {
			return errors.New("choose a purity for this estimate")
		}
		if r.Kind == "gold" && purity.LessThanOrEqual(decimal.NewFromInt(24)) {
			in.Purity = purity.String() + "K"
		}
		r.Purity = in.Purity
		in.Price = r.spotPerGram().Round(8).String()
	default:
		return errors.New("choose a valid metal price type")
	}
	return nil
}

func (r Record) spotPerGram() decimal.Decimal {
	k := strings.ToUpper(strings.TrimSpace(r.Purity))
	base := int64(1000)
	if strings.HasSuffix(k, "K") {
		base = 24
	}
	purity := value(strings.TrimSpace(strings.TrimSuffix(k, "K")))
	return value(r.SpotPrice).Mul(purity).DivRound(troyGrams.Mul(decimal.NewFromInt(base)), 32)
}

type MetalValue struct {
	Grams       string `json:"grams"`
	Liquidation string `json:"liquidation,omitempty"`
	Reference   string `json:"reference,omitempty"`
	Cost        string `json:"cost"`
	UnitPrice   string `json:"unitPrice,omitempty"`
	Basis       string `json:"basis"`
	Source      string `json:"source"`
	AsOf        string `json:"asOf,omitempty"`
	Gain        string `json:"gain,omitempty"`
}

func (r Record) metalValue(q StockQuote) (MetalValue, decimal.Decimal, bool) {
	scale := Scale(r.Currency)
	grams := value(r.Quantity)
	if r.WeightUnit == "ozt" && r.Weight != "" {
		grams = value(r.Weight).Mul(troyGrams)
	}
	cost := value(r.Cost).Add(value(r.AcquisitionFees)).Add(value(r.Workmanship))
	m := MetalValue{Grams: grams.String(), Basis: r.MetalBasis, Cost: cost.StringFixed(scale), Source: "Manual price", AsOf: r.QuoteDate}
	if m.Basis == "" {
		m.Basis = "liquidation"
	}
	bid, ask := value(r.Price), value(r.ReferencePrice)
	if r.MetalPriceType == "manual" && r.Subtype == "brokerage" {
		m.Source = "Last recorded trade · estimate"
	}
	if r.MetalPriceType == "spot" {
		bid = r.spotPerGram()
		if ask.IsZero() {
			ask = bid
		}
		m.Source = "Pure spot estimate"
	}
	if q.Price != "" {
		bid = value(q.Price)
		if q.SellPrice != "" {
			ask = value(q.SellPrice)
		}
		if q.Status == "manual" {
			ask = bid
		}
		if m.Basis == "liquidation" || q.SellPrice != "" || q.Status == "manual" {
			m.Source, m.AsOf = q.Source, q.AsOf
		}
	}
	// Per-gram dealer quotes already reflect the selected karat.
	liquidation := decimal.Max(decimal.Zero, grams.Mul(bid).Sub(value(r.ResaleDeduction)))
	reference := grams.Mul(ask)
	if bid.IsPositive() {
		m.Liquidation = liquidation.StringFixed(scale)
	}
	if ask.IsPositive() {
		m.Reference = reference.StringFixed(scale)
	}
	price, selected := bid, liquidation
	if m.Basis == "reference" {
		price, selected = ask, reference
	}
	if !price.IsPositive() {
		m.Source = "Unavailable"
		m.AsOf = ""
		return m, decimal.Zero, false
	}
	m.UnitPrice = price.Round(8).String()
	if cost.IsPositive() {
		m.Gain = selected.Sub(cost).StringFixed(scale)
	}
	return m, selected, true
}
