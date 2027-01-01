package finance

import (
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Mutate operates on the caller's locked working slice. No write happens until
// the entire request has passed validation, including both transfer endpoints.
func Mutate(records []Record, userID, base, method, id string, input Record, members map[string]bool) ([]Record, error) {
	if id == "" || userID == "" {
		return records, ErrNotFound
	}
	index := -1
	for i := range records {
		if records[i].ID == id {
			index = i
			break
		}
	}
	var previous Record
	switch method {
	case "POST":
		if index >= 0 {
			return records, ErrConflict
		}
	case "PUT", "DELETE":
		if index < 0 || records[index].Owner != userID {
			return records, ErrNotFound
		}
		previous = records[index]
		if (method == "PUT" || input.Version != 0) && input.Version != previous.Version {
			return records, ErrConflict
		}
		if previous.Archived || usesArchive(records, previous) {
			return records, errors.New("restore the archived account before changing its history")
		}
		if method == "DELETE" {
			if previous.Kind == "account" && referenced(records, id) {
				return records, errors.New("archive this account to preserve its linked history")
			}
			return append(records[:index], records[index+1:]...), nil
		}
		if input.Kind != previous.Kind {
			return records, errors.New("a record cannot change kind")
		}
	default:
		return records, errors.New("unsupported operation")
	}

	// Whitelist fields per kind. Never trust identity, cursor or source fields
	// sent back from a client (including on a copy of an existing record).
	next := Record{
		ID: id, Owner: userID, Version: previous.Version + 1,
		Kind: input.Kind, Name: strings.TrimSpace(input.Name), Note: strings.TrimSpace(input.Note),
		Visibility: input.Visibility, SourceID: previous.SourceID,
	}
	if next.Name == "" || !validText(next.Name, 200) || !validText(next.Note, 2000) {
		return records, errors.New("enter a name up to 200 characters and a note up to 2000 characters")
	}
	switch next.Visibility {
	case "", "private":
		next.Visibility = "private"
	case "household":
	case "member":
		if input.MemberID == "" || input.MemberID == userID || !members[input.MemberID] {
			return records, errors.New("select an active household member")
		}
		next.MemberID = input.MemberID
	default:
		return records, errors.New("invalid visibility")
	}
	if !validText(input.DocumentID, 128) || !validText(input.Rail, 100) || !validText(input.Category, 100) {
		return records, errors.New("invalid document, payment method or category")
	}

	switch next.Kind {
	case "account", "gold", "silver", "stock":
		next.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
		if next.Currency == "" {
			next.Currency = base
		}
		if !ValidCurrency(next.Currency) {
			return records, errors.New("choose a valid currency")
		}
	case "budget", "goal":
		if input.Currency != "" && input.Currency != base {
			return records, errors.New("plans use the household base currency")
		}
		next.Currency = base
	case "expense", "income", "transfer", "recurring", "certificate":
		account, err := linkedAccount(records, input.AccountID, next)
		if err != nil {
			return records, err
		}
		next.AccountID = account.ID
		next.Currency = account.Currency
		if input.Date < account.Date {
			return records, errors.New("the entry cannot precede the account opening date")
		}
		if input.Currency != "" && input.Currency != account.Currency {
			return records, errors.New("entry and account currencies must match")
		}
	default:
		return records, errors.New("unknown record kind")
	}

	if next.Kind != "account" && next.Kind != "budget" && next.Kind != "goal" {
		if !validDate(input.Date) {
			return records, errors.New("enter a valid date")
		}
		next.Date = input.Date
	}
	scale := Scale(next.Currency)
	if next.Kind == "account" {
		if err := next.account(input, previous, records); err != nil {
			return records, err
		}
	} else if next.Kind == "gold" || next.Kind == "silver" || next.Kind == "stock" {
		if input.Market == "CRYPTO" && (next.Kind != "stock" || input.Subtype == "brokerage" ||
			(previous.ID != "" && (previous.Subtype == "brokerage" || previous.Currency != "USD" ||
				(previous.Market != "" && previous.Market != "CRYPTO")))) {
			return records, errors.New("crypto pricing requires a manually tracked USD holding")
		}
		if err := next.holding(input); err != nil {
			return records, err
		}
	} else {
		amount, err := positive("amount", input.Amount, scale)
		if err != nil {
			return records, err
		}
		next.Amount = amount
	}

	switch next.Kind {
	case "income", "expense", "transfer":
		if !validText(input.Shop, 100) {
			return records, errors.New("shop must be at most 100 characters")
		}
		if !ValidLabel(input.Subcategory, 100) {
			return records, errors.New("enter a subcategory up to 100 characters on one line")
		}
		next.Subcategory = strings.TrimSpace(input.Subcategory)
		tags, err := ValidTags(input.Tags)
		if err != nil {
			return records, err
		}
		next.Tags = tags
		next.Shop = strings.TrimSpace(input.Shop)
		next.DocumentID = input.DocumentID
		next.Rail = strings.TrimSpace(input.Rail)
		next.Category = category(input.Category)
		if next.Kind == "transfer" {
			if err := next.transfer(input, records); err != nil {
				return records, err
			}
		}
	case "recurring", "certificate":
		if err := next.schedule(input, previous); err != nil {
			return records, err
		}
	case "budget":
		if err := next.budgetOptions(input); err != nil {
			return records, err
		}
		next.Category = strings.TrimSpace(input.Category)
		if next.Category == "" {
			return records, errors.New("select a budget category")
		}
		for _, b := range records {
			if b.Kind == "budget" && b.ID != id && b.Owner == userID && strings.EqualFold(b.Category, next.Category) {
				return records, errors.New("a monthly budget already exists for this category")
			}
		}
	case "goal":
		if input.EndDate != "" && !validDate(input.EndDate) {
			return records, errors.New("invalid target date")
		}
		next.EndDate = input.EndDate
		saved, err := nonnegative("saved amount", input.Saved, scale)
		if err != nil {
			return records, err
		}
		next.Saved = saved
		switch input.GoalArt {
		case "", "none", "home", "travel", "study", "car", "reserve":
			next.GoalArt = input.GoalArt
		default:
			return records, errors.New("choose a savings goal illustration")
		}
		next.GoalHistory = append([]GoalChange(nil), previous.GoalHistory...)
		stamp := time.Now().UTC().Format(time.DateOnly)
		if len(next.GoalHistory) == 0 {
			opening := previous.Saved
			if method == "POST" {
				opening = saved
			}
			next.GoalHistory = append(next.GoalHistory, GoalChange{Day: stamp, Amount: value(opening).String(), Opening: true})
		}
		if delta := value(saved).Sub(value(previous.Saved)); method != "POST" && !delta.IsZero() {
			next.GoalHistory = append(next.GoalHistory, GoalChange{Day: stamp, Amount: delta.String()})
		}
	}

	if index < 0 {
		return append(records, next), nil
	}
	records[index] = next
	if next.Kind == "account" {
		// A reduction of account visibility is permanent for attached
		// records. Later broadening the account cannot reshare them silently.
		for i := range records {
			child := &records[i]
			if (child.AccountID == id || child.ToID == id) && !allows(next, *child) {
				child.Visibility = "private"
				child.MemberID = ""
				child.Version++
			}
		}
	}
	return records, nil
}

func category(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "Uncategorized"
	}
	return s
}

func referenced(records []Record, id string) bool {
	for _, r := range records {
		if r.AccountID == id || r.ToID == id {
			return true
		}
	}
	return false
}

func allows(account, entry Record) bool {
	if account.Kind != "account" || account.Owner != entry.Owner {
		return false
	}
	return account.Visibility == "household" || entry.Visibility == "private" ||
		(account.Visibility == "member" && entry.Visibility == "member" && account.MemberID == entry.MemberID)
}

func linkedAccount(records []Record, id string, entry Record) (Record, error) {
	for _, account := range records {
		if account.ID != id || account.Kind != "account" || account.Owner != entry.Owner {
			continue
		}
		if account.Archived {
			return Record{}, errors.New("restore the archived account before posting")
		}
		if !allows(account, entry) {
			return Record{}, errors.New("entry visibility cannot exceed its account")
		}
		return account, nil
	}
	return Record{}, errors.New("select an account you own")
}

func (r *Record) transfer(input Record, records []Record) error {
	if r.AccountID == input.ToID {
		return errors.New("choose a different destination")
	}
	dest, err := linkedAccount(records, input.ToID, *r)
	if err != nil {
		return err
	}
	r.ToID = dest.ID
	if r.Date < dest.Date {
		return errors.New("the transfer cannot precede the destination opening date")
	}
	r.Category = "Transfer"
	if input.ToAmount == "" && dest.Currency == r.Currency {
		r.ToAmount = r.Amount
		return nil
	}
	r.ToAmount, err = positive("destination amount", input.ToAmount, Scale(dest.Currency))
	if err != nil {
		return err
	}
	if dest.Currency == r.Currency && r.ToAmount != r.Amount {
		return errors.New("both sides of a same-currency transfer must match")
	}
	return nil
}

func (r *Record) holding(input Record) error {
	var err error
	r.DocumentID = input.DocumentID
	if r.Kind != "stock" {
		if err = r.prepareMetal(&input); err != nil {
			return err
		}
	}
	if r.Quantity, err = positive("quantity", input.Quantity, 8); err != nil {
		return err
	}
	if input.Market == "" || input.Price != "" {
		if r.Price, err = positive("unit price", input.Price, 8); err != nil {
			return err
		}
	}
	if r.Cost, err = nonnegative("cost", input.Cost, Scale(r.Currency)); err != nil {
		return err
	}
	if r.Kind == "stock" {
		r.Ticker = strings.ToUpper(strings.TrimSpace(input.Ticker))
		if r.Ticker == "" || !validText(r.Ticker, 40) {
			return errors.New("enter the stock ticker")
		}
		if input.Market != "" {
			r.Market = input.Market
			r.Ticker = normalizeTicker(r.Market, r.Ticker)
			if r.Market == "CRYPTO" {
				if r.Currency != "USD" || DigitalAssets()[r.Ticker] == "" {
					return errors.New("choose a supported crypto asset in USD")
				}
				return nil
			}
			if !r.Instrument().Valid(r.Currency) {
				return errors.New("use an EGX ticker in EGP or a US ticker in USD")
			}
			if r.Market == "EGX" && egpListings[r.Ticker] == "" {
				return errors.New("unverified EGP listing. Check the EGX ticker or choose manual pricing in its trading currency")
			}
		}
	} else if input.Market != "" {
		r.Market = input.Market
		r.Purity = strings.TrimSpace(input.Purity)
		if r.Kind == "gold" {
			r.Purity = strings.TrimSpace(strings.TrimSuffix(strings.ToUpper(r.Purity), "K")) + "K"
		}
		if r.Market != "METALS" || !r.Instrument().Valid(r.Currency) {
			return errors.New("automatic EGP prices cover 18K, 21K or 24K gold and 925 or 999 silver")
		}
	} else {
		r.Purity = strings.TrimSpace(input.Purity)
		s := strings.TrimSpace(strings.TrimSuffix(strings.ToUpper(r.Purity), "K"))
		purity, err := number(s, 4)
		if err != nil || !purity.IsPositive() || purity.GreaterThan(decimal.NewFromInt(1000)) {
			return errors.New("enter the purity as karats or fineness")
		}
		if strings.HasSuffix(strings.ToUpper(r.Purity), "K") && (r.Kind != "gold" || purity.GreaterThan(decimal.NewFromInt(24))) {
			return errors.New("gold purity in karats cannot exceed 24")
		}
	}
	return nil
}
