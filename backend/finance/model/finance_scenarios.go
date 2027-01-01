package model

import (
	"fmt"
	"lifeos/backend/internal/platform"
	"math"
	"net/http"
	"strconv"
	"strings"
)

// The projection is deliberately independent of journal and account writes.
// Net worth already includes liabilities. Paying principal moves cash into
// equity, so it affects liquidity but must not reduce net worth a second time.
type ScenarioInput struct {
	Start  float64           `json:"start"`
	Values map[string]string `json:"values"`
}

type scenarioField struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Group  string `json:"group"`
	Preset string `json:"preset,omitempty"`
}

var scenarioFields = []scenarioField{
	{"income", "Monthly take-home", "Cash flow", ""},
	{"expense", "Monthly spending before debt", "Cash flow", ""},
	{"cash", "Available cash today", "Cash flow", ""},
	{"years", "Projection years", "Cash flow", "5"},
	{"raise", "Monthly salary change (+/−)", "What changes", ""},
	{"lost", "Months without income at start", "What changes", ""},
	{"cost", "One-time purchase now", "What changes", ""},
	{"extra", "Additional debt payment per month", "What changes", ""},
	{"goal", "Savings target in today's money", "Targets", ""},
	{"freedom", "Independence target · years of annual spending", "Targets", "25"},
	{"debt", "Debt already in net worth", "Financing", ""},
	{"rate", "Annual debt rate %", "Financing", ""},
	{"pay", "Regular monthly payment", "Financing", ""},
	{"principal", "Current invested assets in base currency", "Asset assumptions", ""},
	{"gain", "Annual asset price return %", "Asset assumptions", ""},
	{"foreign", "Invested share priced in USD %", "Asset assumptions", ""},
	{"inflation", "Baseline annual inflation %", "Purchasing power", ""},
	{"newInflation", "Scenario inflation % · blank keeps baseline", "Purchasing power", ""},
	{"usd", "Base currency per USD today", "Purchasing power", ""},
	{"fx", "Baseline annual change in USD rate %", "Purchasing power", ""},
	{"newFx", "Scenario USD rate change % · blank keeps baseline", "Purchasing power", ""},
	{"gold", "Base currency per gram of gold today", "Purchasing power", ""},
	{"goldRate", "Annual change in gold price %", "Purchasing power", ""},
	{"custom", "Base currency per custom unit today", "Purchasing power", ""},
	{"customRate", "Annual change in unit price %", "Purchasing power", ""},
}

func FinanceScenarios(r *http.Request, base string) (any, error) {
	var in ScenarioInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	return ProjectCashFlows(in, base)
}

func ProjectCashFlows(in ScenarioInput, base string) (platform.Fields, error) {
	if math.Abs(in.Start) > 1e20 || math.IsNaN(in.Start) {
		return nil, platform.Bad("Check your opening balance")
	}
	if in.Values == nil {
		return platform.Fields{"fields": scenarioFields}, nil
	}
	v := map[string]float64{}
	for _, f := range scenarioFields {
		raw := strings.TrimSpace(in.Values[f.Key])
		if raw == "" {
			raw = f.Preset
		}
		if raw == "" {
			continue
		}
		n, e := strconv.ParseFloat(raw, 64)
		low, high := 0.0, 1e15
		switch f.Key {
		case "years":
			low, high = 1, 50
		case "lost":
			high = 600
		case "rate", "foreign", "freedom":
			high = 100
		case "raise":
			low = -1e15
		case "gain", "inflation", "newInflation", "fx", "newFx", "goldRate", "customRate":
			low, high = -90, 100
		case "usd", "gold", "custom":
			if n > 0 && n < 1e-8 {
				return nil, platform.Bad("Use a price of at least 0.00000001")
			}
		}
		if e != nil || math.IsInf(n, 0) || math.IsNaN(n) || n < low || n > high || ((f.Key == "lost" || f.Key == "years") && n != math.Trunc(n)) {
			return nil, platform.Bad(fmt.Sprintf("Check %s (%g to %g)", f.Title, low, high))
		}
		v[f.Key] = n
	}
	if v["raise"] < -v["income"] {
		return nil, platform.Bad("Salary after the change must be zero or higher")
	}
	if base == "USD" {
		v["usd"] = 1
		v["fx"] = 0
		v["newFx"] = 0
	}
	if _, ok := v["newInflation"]; !ok {
		v["newInflation"] = v["inflation"]
	}
	if _, ok := v["newFx"]; !ok {
		v["newFx"] = v["fx"]
	}
	years := int(v["years"])
	type result struct {
		stats  []string
		annual []float64
	}
	calc := func(changed bool) result {
		inflation, fx, pay := v["inflation"], v["fx"], v["pay"]
		income, lost, purchase := v["income"], 0, 0.
		if changed {
			inflation = v["newInflation"]
			fx = v["newFx"]
			pay += v["extra"]
			income += v["raise"]
			lost = int(v["lost"])
			purchase = v["cost"]
		}
		debt, cash := v["debt"], v["cash"]-purchase
		flow, interest, assets, currency, spending, adjustment := 0., 0., 0., 0., v["expense"], 1.
		worth := in.Start - purchase
		annual := []float64{worth}
		paid, target, independent := -1, -1, -1
		factor := func(rate float64, m int) float64 { return math.Pow(1+rate/100, float64(m)/12) }
		for m := 0; m <= 12*years; m++ {
			adjustment = factor(inflation, m)
			spending = v["expense"] * adjustment
			if m > 0 {
				earned := income
				if m <= lost {
					earned = 0
				}
				charge := debt * v["rate"] / 1200
				interest += charge
				payment := math.Min(pay, debt+charge)
				debt = math.Max(0, debt+charge-payment)
				flow += earned - spending
				cash += earned - spending - payment
				assets = v["principal"] * (factor(v["gain"], m) - 1)
				currency = (v["principal"] + assets) * v["foreign"] / 100 * (factor(fx, m) - 1)
				worth = in.Start - purchase + flow - interest + assets + currency
				if m%12 == 0 {
					annual = append(annual, worth)
				}
			}
			if paid < 0 && debt < .005 {
				paid = m
			}
			if target < 0 && cash >= v["goal"]*adjustment {
				target = m
			}
			if independent < 0 && cash+v["principal"]+assets+currency-debt >= spending*12*v["freedom"] {
				independent = m
			}
		}
		timeLabel := func(m int) string {
			if m < 0 {
				return "Beyond horizon"
			}
			if m == 0 {
				return "Today"
			}
			return fmt.Sprintf("Month %d", m)
		}
		money := func(n float64) string { return strconv.FormatFloat(n, 'f', 2, 64) }
		units := func(key, rate string) string {
			if v[key] == 0 {
				return "Missing unit price"
			}
			return money(worth / v[key] / factor(v[rate], years*12))
		}
		usd := "Missing USD rate"
		if v["usd"] > 0 {
			usd = money(worth / v["usd"] / factor(fx, years*12))
		}
		reserve, goal, freedom, payoff := "Add spending", "Set a goal", "Add spending and target", "No debt"
		if spending > 0 {
			reserve = money(math.Max(0, cash)/spending) + " months"
			if v["freedom"] > 0 {
				freedom = timeLabel(independent)
			}
		}
		if v["goal"] > 0 {
			goal = timeLabel(target)
		}
		if v["debt"] > 0 {
			payoff = timeLabel(paid)
		}
		return result{[]string{money(worth), money(worth / adjustment), money(cash), reserve, goal, payoff, freedom, money(flow), money(-purchase), money(-interest), money(assets), money(currency), money(worth/adjustment - worth), usd, units("gold", "goldRate"), units("custom", "customRate"), money(debt)}, annual}
	}
	a, b := calc(false), calc(true)
	labels := []string{"Net worth · " + base, "In today's " + base, "Ending cash", "Emergency reserve", "Savings goal", "Debt paid", "Independence target", "Income minus spending", "Upfront purchase", "Interest cost", "Asset price change", "Currency movement", "Purchasing power effect", "USD equivalent", "Grams of gold", "Custom units", "Remaining debt"}
	rows := []platform.Fields{}
	for i, l := range labels {
		rows = append(rows, platform.Fields{"label": l, "baseline": a.stats[i], "scenario": b.stats[i]})
	}
	return platform.Fields{"rows": rows, "baseline": a.annual, "scenario": b.annual, "years": years}, nil
}
