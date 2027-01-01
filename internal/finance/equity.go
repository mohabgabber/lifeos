package finance

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

type EquityOpening struct {
	Existing      bool   `json:"existing,omitempty"`
	Kind          string `json:"kind,omitempty"`
	MetalCurrency string `json:"metalCurrency,omitempty"`
	Form          string `json:"form,omitempty"`
	Purity        string `json:"purity,omitempty"`
	Pieces        string `json:"pieces,omitempty"`
	GramsPerPiece string `json:"gramsPerPiece,omitempty"`
	Workmanship   string `json:"workmanship,omitempty"`

	Name       string `json:"name"`
	Market     string `json:"market"`
	Ticker     string `json:"ticker"`
	AccountID  string `json:"accountId"`
	Date       string `json:"date"`
	Quantity   string `json:"quantity"`
	Price      string `json:"price"`
	Commission string `json:"commission,omitempty"`
	Visibility string `json:"visibility,omitempty"`
	MemberID   string `json:"memberId,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Share ratios accept JSON integers and decimal strings without conversion
// through a floating-point number. Responses always contain strings.
type EquityInteger string

func (n *EquityInteger) UnmarshalJSON(data []byte) error {
	raw := string(data)
	if strings.HasPrefix(raw, "\"") {
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
	}
	if raw == "" || len(raw) > 15 || strings.Trim(raw, "0123456789") != "" {
		return errors.New("enter a whole share ratio")
	}
	*n = EquityInteger(raw)
	return nil
}

type EquityTrade struct {
	Pieces        string `json:"pieces,omitempty"`
	GramsPerPiece string `json:"gramsPerPiece,omitempty"`
	Workmanship   string `json:"workmanship,omitempty"`

	Kind        string        `json:"kind"`
	Date        string        `json:"date"`
	Quantity    string        `json:"quantity,omitempty"`
	Price       string        `json:"price,omitempty"`
	Commission  string        `json:"commission,omitempty"`
	Amount      string        `json:"amount,omitempty"`
	Numerator   EquityInteger `json:"numerator,omitempty"`
	Denominator EquityInteger `json:"denominator,omitempty"`
	Note        string        `json:"note,omitempty"`
}

type EquityOrder struct {
	Version int `json:"version"`
	EquityTrade
}

type EquityEvent struct {
	Existing bool   `json:"existing,omitempty"`
	ID       string `json:"id"`
	EquityTrade
	Cash          string `json:"cash"`
	Realized      string `json:"realized"`
	QuantityAfter string `json:"quantityAfter"`
	CostAfter     string `json:"costAfter"`
	Reverses      string `json:"reverses,omitempty"`
	ReversedBy    string `json:"reversedBy,omitempty"`
}

type EquityLot struct {
	ID       string `json:"id"`
	Date     string `json:"date"`
	Quantity string `json:"quantity"`
	Cost     string `json:"cost"`
}

type EquityBook struct {
	ID           string        `json:"id"`
	Version      int           `json:"version"`
	InstrumentID string        `json:"instrumentId"`
	Position     Record        `json:"position"`
	Realized     string        `json:"realized"`
	Dividends    string        `json:"dividends"`
	Commissions  string        `json:"commissions"`
	Lots         []EquityLot   `json:"lots"`
	Events       []EquityEvent `json:"events"`
}

func EquityVisible(r, account Record, actor, scope string) bool {
	return accessible(r, actor, scope, map[string]Record{account.ID: account})
}

func EquityAccount(r, account Record) error {
	if _, err := linkedAccount([]Record{account}, r.AccountID, r); err != nil {
		return err
	}
	manual := r.Market == "" && r.MetalPriceType == "manual" && (r.Kind == "gold" || r.Kind == "silver") &&
		ValidCurrency(account.Currency) && (Instrument{"METALS", r.Kind + r.Purity}).Valid("EGP")
	if account.Subtype == "liability" || account.Currency != r.Currency || (!manual && !r.Instrument().Valid(account.Currency)) {
		return errors.New("use an active non-liability account in the exchange currency")
	}
	if r.Date < account.Date {
		return errors.New("the purchase cannot precede the cash account opening date")
	}
	return nil
}

func OpenEquity(input EquityOpening, account Record, members map[string]bool, owner, id, eventID, today string) (EquityBook, error) {
	var book EquityBook
	market := strings.ToUpper(strings.TrimSpace(input.Market))
	ticker := normalizeTicker(market, strings.ToUpper(strings.TrimSpace(input.Ticker)))
	r := Record{ID: id, Owner: owner, Kind: "stock", Subtype: "brokerage", Name: strings.TrimSpace(input.Name), Date: input.Date,
		Market: market, Ticker: ticker, AccountID: input.AccountID, Visibility: input.Visibility, Currency: account.Currency, Note: strings.TrimSpace(input.Note), Quantity: "0", Cost: "0"}
	if r.Name == "" || !ValidLabel(r.Name, 170) {
		return book, errors.New("enter the position name on one line")
	}
	metal := input.Kind == "gold" || input.Kind == "silver"
	if metal {
		if ticker != "" || (market != "" && market != "METALS" && market != "GRADED") || !slices.Contains([]string{"Bar", "Coin", "Jewellery", "Other"}, input.Form) {
			return book, errors.New("choose a physical metal form and grade")
		}
		r.Kind, r.Purity, r.Provider = input.Kind, strings.ToUpper(strings.TrimSpace(input.Purity)), input.Form
		r.Market, r.MetalPriceType, r.MetalBasis = "METALS", "dealer", "liquidation"
		if market == "GRADED" {
			if input.MetalCurrency != account.Currency || input.MetalCurrency == "EGP" {
				return book, errors.New("use the selected purchase currency for the cash account")
			}
			// Never apply an EGP dealer quote to an account in another currency.
			r.Market, r.MetalPriceType = "", "manual"
		} else if input.MetalCurrency != "" && input.MetalCurrency != "EGP" {
			return book, errors.New("dealer prices require Egyptian pounds")
		}
	} else if (input.Kind != "" && input.Kind != "stock") || input.MetalCurrency != "" || input.Purity != "" || input.Form != "" || market != "US" && market != "EGX" {
		return book, errors.New("choose EGX or US")
	}
	if market == "EGX" && egpListings[ticker] == "" {
		return book, errors.New("select a listed Egyptian Exchange instrument in EGP")
	}
	switch r.Visibility {
	case "":
		r.Visibility = "private"
	case "private", "household":
	case "member":
		if !members[input.MemberID] || input.MemberID == "" || input.MemberID == owner {
			return book, errors.New("select an active household member")
		}
		r.MemberID = input.MemberID
	default:
		return book, errors.New("choose a valid audience")
	}
	if err := EquityAccount(r, account); err != nil {
		return book, err
	}
	book.Position = r
	opened, err := book.Post(EquityOrder{EquityTrade: EquityTrade{Kind: "buy", Date: input.Date, Quantity: input.Quantity, Price: input.Price, Commission: input.Commission, Note: r.Note, Pieces: input.Pieces, GramsPerPiece: input.GramsPerPiece, Workmanship: input.Workmanship}}, eventID, today)
	if err != nil || !input.Existing {
		return opened, err
	}
	// Opening inventory already belongs to the owner. Retain the FIFO lot,
	// including paid costs, without paying for it a second time.
	opened.Events[0].Existing = true
	return EquityHistory(opened.Position, opened.Events)
}

func (order *EquityTrade) validate(previous, today string, scale int32) error {
	if !validDate(order.Date) || order.Date < previous || order.Date > today {
		return errors.New("use a date from the last position event through today")
	}
	order.Note = strings.TrimSpace(order.Note)
	if !validText(order.Note, 2000) {
		return errors.New("use a note of up to 2000 characters")
	}
	hasTrade := order.Quantity != "" || order.Price != ""
	hasRatio := order.Numerator != "" || order.Denominator != ""
	invalid := errors.New("check the fields for this position event")
	var err error
	switch order.Kind {
	case "buy", "sell":
		if hasRatio || order.Amount != "" {
			return invalid
		}
		order.Quantity, err = positive("quantity", order.Quantity, 8)
		if err != nil {
			return err
		}
		order.Price, err = positive("price", order.Price, 8)
		if err != nil {
			return err
		}
	case "dividend":
		if hasTrade || hasRatio {
			return invalid
		}
		order.Amount, err = positive("gross dividend", order.Amount, 2)
		if err != nil {
			return err
		}
	case "split":
		if hasTrade || order.Commission != "" {
			return invalid
		}
		n, e := positive("new shares", string(order.Numerator), 0)
		if e != nil {
			return e
		}
		d, e := positive("old shares", string(order.Denominator), 0)
		if e != nil {
			return e
		}
		if n == d {
			return errors.New("the split ratio must change the number of shares")
		}
		order.Numerator, order.Denominator = EquityInteger(n), EquityInteger(d)
		order.Amount, err = nonnegative("cash component", order.Amount, 2)
		return err
	case "reverse":
		if hasTrade || hasRatio || order.Commission != "" || order.Amount != "" {
			return invalid
		}
		if order.Note == "" || order.Date != today {
			return errors.New("enter a reason and use today's date to reverse an event")
		}
		return nil
	default:
		return errors.New("choose a supported position event")
	}
	order.Commission, err = nonnegative("commission", order.Commission, scale)
	return err
}

func (book EquityBook) Post(order EquityOrder, id, today string) (EquityBook, error) {
	r := book.Position
	if order.Version != r.Version {
		return book, ErrConflict
	}
	if err := order.validate(max(r.Date, r.LastDate), today, Scale(r.Currency)); err != nil {
		return book, err
	}
	metal := r.Kind == "gold" || r.Kind == "silver"
	if metal && order.Kind != "buy" && order.Kind != "sell" && order.Kind != "reverse" {
		return book, errors.New("metals only support purchases, sales and reversals")
	}
	if order.GramsPerPiece != "" || order.Pieces != "" {
		if !metal || (order.Kind != "buy" && order.Kind != "sell") {
			return book, errors.New("piece weights require a metal transaction")
		}
		var err error
		if order.Pieces, err = positive("pieces", order.Pieces, 0); err != nil {
			return book, err
		}
		if order.GramsPerPiece, err = positive("grams per piece", order.GramsPerPiece, 8); err != nil {
			return book, err
		}
		if !value(order.Quantity).Equal(value(order.Pieces).Mul(value(order.GramsPerPiece))) {
			return book, errors.New("piece weights must add up to the total grams")
		}
	}
	if order.Workmanship != "" {
		if !metal || order.Kind != "buy" {
			return book, errors.New("workmanship requires a metal purchase")
		}
		var err error
		if order.Workmanship, err = nonnegative("workmanship", order.Workmanship, Scale(r.Currency)); err != nil {
			return book, err
		}
	}
	event := EquityEvent{ID: id, EquityTrade: order.EquityTrade}
	if event.Kind == "reverse" {
		for i := len(book.Events) - 1; i >= 0; i-- {
			last := book.Events[i]
			if last.ReversedBy != "" || last.Kind == "reverse" {
				continue
			}
			event.Reverses = last.ID
			event.Cash = value(last.Cash).Neg().String()
			event.Realized = value(last.Realized).Neg().String()
			break
		}
		if event.Reverses == "" {
			return book, errors.New("no active event to reverse")
		}
	}
	r.Version++
	r.LastDate = event.Date
	events := append(slices.Clone(book.Events), event)
	return EquityHistory(r, events)
}

// Reversals undo the latest active event only. This stack restores the exact
// original FIFO lots after partial sales and rounded splits without attempting
// to divide a rounded share balance by an inverse ratio.
func EquityHistory(r Record, events []EquityEvent) (EquityBook, error) {
	book := EquityBook{ID: r.ID, Version: r.Version, InstrumentID: r.Market + "-" + r.Instrument().Ticker, Position: r, Realized: "0", Dividends: "0", Commissions: "0", Lots: []EquityLot{}, Events: events}
	active := make([]int, 0, len(events))
	for i, event := range events {
		if event.Kind != "reverse" {
			active = append(active, i)
			continue
		}
		if len(active) == 0 || events[active[len(active)-1]].ID != event.Reverses {
			return book, errors.New("position history has an invalid reversal")
		}
		events[active[len(active)-1]].ReversedBy = event.ID
		active = active[:len(active)-1]
	}
	book.Position.Quantity, book.Position.Cost = "0", "0"
	if r.MetalPriceType == "manual" && r.Market == "" {
		book.Position.Price, book.Position.QuoteDate = "", ""
		book.InstrumentID = ""
	}
	for _, i := range active {
		if err := book.apply(&events[i]); err != nil {
			return book, err
		}
	}
	if len(events) > 0 && events[len(events)-1].Kind == "reverse" {
		last := &events[len(events)-1]
		last.QuantityAfter, last.CostAfter = book.Position.Quantity, book.Position.Cost
	}
	return book, nil
}

func (book *EquityBook) apply(event *EquityEvent) error {
	quantity, cost := value(book.Position.Quantity), value(book.Position.Cost)
	cash, gain, fee := decimal.Zero, decimal.Zero, decimal.Zero
	if event.Commission != "" {
		fee = value(event.Commission)
	}
	if event.Kind != "buy" && quantity.IsZero() {
		return errors.New("buy units before recording this event")
	}
	switch event.Kind {
	case "buy", "sell":
		shares := value(event.Quantity)
		gross := shares.Mul(value(event.Price)).Round(Scale(book.Position.Currency))
		if book.Position.MetalPriceType == "manual" && book.Position.Market == "" {
			book.Position.Price, book.Position.QuoteDate = event.Price, event.Date
		}
		if !gross.IsPositive() {
			return errors.New("the trade rounds to zero in this currency")
		}
		if event.Kind == "buy" {
			spent := gross.Add(fee).Add(value(event.Workmanship))
			if !event.Existing {
				cash = spent.Neg()
			}
			quantity, cost = quantity.Add(shares), cost.Add(spent)
			book.Lots = append(book.Lots, EquityLot{ID: event.ID, Date: event.Date, Quantity: event.Quantity, Cost: spent.String()})
		} else {
			if shares.GreaterThan(quantity) {
				return errors.New("cannot sell more units than this position holds")
			}
			cash = gross.Sub(fee)
			allocated := book.sellFIFO(shares)
			gain = cash.Sub(allocated)
			quantity, cost = quantity.Sub(shares), cost.Sub(allocated)
		}
	case "dividend":
		cash = value(event.Amount).Sub(fee)
		book.Dividends = value(book.Dividends).Add(cash).String()
	case "split":
		newShares := value(string(event.Numerator))
		oldShares := value(string(event.Denominator))
		// Round cumulative shares so several fractional lots cannot silently
		// add up to more (or fewer) units than the split of the whole holding.
		before, after := decimal.Zero, decimal.Zero
		for i, lot := range book.Lots {
			before = before.Add(value(lot.Quantity))
			total := before.Mul(newShares).DivRound(oldShares, 8)
			converted := total.Sub(after)
			if !converted.IsPositive() {
				return errors.New("the split leaves a lot below the supported share precision")
			}
			book.Lots[i].Quantity = converted.String()
			after = total
		}
		quantity = after
		cash = value(event.Amount)
		gain = cash
	default:
		return errors.New("unrecognized position event")
	}
	if event.Kind != "buy" && cash.IsNegative() {
		return errors.New("commission cannot exceed the proceeds")
	}
	for _, v := range []decimal.Decimal{quantity, cost, cash, gain} {
		if _, err := number(v.String(), 8); err != nil {
			return errors.New("position exceeds the supported amount")
		}
	}
	book.Commissions = value(book.Commissions).Add(fee).String()
	book.Realized = value(book.Realized).Add(gain).String()
	book.Position.Quantity, book.Position.Cost = quantity.String(), cost.String()
	event.Cash, event.Realized = cash.String(), gain.String()
	event.QuantityAfter, event.CostAfter = book.Position.Quantity, book.Position.Cost
	return nil
}

// A partial sale consumes the rounded share of the remaining basis. The last
// share always receives the remainder, including any rounding difference.
func (book *EquityBook) sellFIFO(shares decimal.Decimal) decimal.Decimal {
	allocated := decimal.Zero
	for shares.IsPositive() {
		lot := &book.Lots[0]
		quantity, cost := value(lot.Quantity), value(lot.Cost)
		if shares.LessThan(quantity) {
			part := cost.Mul(shares).DivRound(quantity, Scale(book.Position.Currency))
			lot.Quantity, lot.Cost = quantity.Sub(shares).String(), cost.Sub(part).String()
			return allocated.Add(part)
		}
		allocated = allocated.Add(cost)
		shares = shares.Sub(quantity)
		book.Lots = book.Lots[1:]
	}
	return allocated
}
