package finance

import (
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// CertificateTerms retain the original commitment. The legacy certificate
// projection holds the outstanding principal and the next scheduled date.
type CertificateTerms struct {
	Name       string            `json:"name"`
	Issuer     string            `json:"issuer"`
	Amount     string            `json:"amount"`
	Currency   string            `json:"currency,omitempty"`
	FundingID  string            `json:"fundingId"`
	AccountID  string            `json:"accountId,omitempty"`
	Date       string            `json:"date"`
	EndDate    string            `json:"endDate"`
	Rate       string            `json:"rate"`
	Basis      string            `json:"basis"`
	Frequency  string            `json:"frequency"`
	DayCount   string            `json:"dayCount"`
	Steps      []CertificateStep `json:"steps,omitempty"`
	Reinvest   bool              `json:"reinvest"`
	Renew      bool              `json:"renew"`
	Note       string            `json:"note,omitempty"`
	DocumentID string            `json:"documentId,omitempty"`
	Visibility string            `json:"visibility,omitempty"`
	MemberID   string            `json:"memberId,omitempty"`
}

type CertificateStep struct {
	Date string `json:"date"`
	Rate string `json:"rate"`
}

type CertificateFlow struct {
	Date             string `json:"date"`
	Kind             string `json:"kind"`
	Status           string `json:"status"`
	Principal        string `json:"principal"`
	PrincipalDelta   string `json:"principalDelta"`
	Interest         string `json:"interest"`
	ExpectedInterest string `json:"expectedInterest"`
	Penalty          string `json:"penalty"`
	Amount           string `json:"amount"`
}

type CertificatePosition struct {
	Record Record
	Terms  CertificateTerms
	Cycle  string
	Status string
}

func certificateRate(rate string) (string, error) {
	n, err := number(rate, 8)
	if err != nil || n.IsNegative() {
		return "", errors.New("enter a nonnegative percentage with up to 8 decimal places")
	}
	return n.String(), nil
}

func NewCertificate(t CertificateTerms, accounts []Record, members map[string]bool, owner, id, today string) (CertificatePosition, error) {
	var p CertificatePosition
	t.Name, t.Issuer, t.Note = strings.TrimSpace(t.Name), strings.TrimSpace(t.Issuer), strings.TrimSpace(t.Note)
	if t.Name == "" || t.Issuer == "" || !ValidLabel(t.Name, 170) || !ValidLabel(t.Issuer, 120) || !validText(t.Note, 2000) || !validText(t.DocumentID, 128) {
		return p, errors.New("enter a certificate name and issuer")
	}
	if !validDate(t.Date) || !validDate(t.EndDate) || t.Date >= t.EndDate || t.Date > today {
		return p, errors.New("choose an opening date through today and a later maturity date")
	}
	if (t.Basis != "annual" && t.Basis != "monthly") || (t.Frequency != "annual" && t.Frequency != "monthly") {
		return p, errors.New("choose monthly or annual rates and payouts")
	}
	switch t.DayCount {
	case "periodic", "actual365", "actual360", "30E360":
	default:
		return p, errors.New("select a supported day count")
	}
	if len(t.Steps) > 20 {
		return p, errors.New("use up to 20 rate changes")
	}
	var err error
	t.Rate, err = certificateRate(t.Rate)
	if err != nil {
		return p, err
	}
	previous := t.Date
	for i, step := range t.Steps {
		if !validDate(step.Date) || step.Date <= previous || step.Date >= t.EndDate {
			return p, errors.New("enter rate changes in increasing date order between opening and maturity")
		}
		t.Steps[i].Rate, err = certificateRate(step.Rate)
		if err != nil {
			return p, err
		}
		previous = step.Date
	}
	if t.AccountID == "" {
		t.AccountID = t.FundingID
	}
	switch t.Visibility {
	case "":
		t.Visibility = "private"
	case "private", "household":
	case "member":
		if !members[t.MemberID] || t.MemberID == owner || t.MemberID == "" {
			return p, errors.New("select an active household member")
		}
	default:
		return p, errors.New("choose a valid audience")
	}
	if t.Visibility != "member" {
		t.MemberID = ""
	}
	r := Record{ID: id, Owner: owner, Kind: "certificate", Subtype: "funded", Version: 1, Name: t.Name, Provider: t.Issuer,
		AccountID: t.AccountID, ToID: t.FundingID, Date: t.Date, EndDate: t.EndDate, Rate: t.Rate, Basis: t.Basis, Frequency: t.Frequency,
		Visibility: t.Visibility, MemberID: t.MemberID, Note: t.Note, DocumentID: t.DocumentID}
	if err = checkCertificateAccounts(r, accounts); err != nil {
		return p, err
	}
	for _, a := range accounts {
		if a.ID == t.FundingID {
			r.Currency = a.Currency
		}
	}
	if t.Currency != "" && t.Currency != r.Currency {
		return p, errors.New("the certificate must use its funding account currency")
	}
	t.Currency = r.Currency
	t.Amount, err = positive("principal", t.Amount, Scale(t.Currency))
	if err != nil {
		return p, err
	}
	r.Amount = t.Amount
	p = CertificatePosition{Record: r, Terms: t, Status: "active", Cycle: t.Date}
	p.Record.NextDate = p.nextDate()
	return p, nil
}

func checkCertificateAccounts(r Record, accounts []Record) error {
	currency := r.Currency
	for _, id := range []string{r.ToID, r.AccountID} {
		a, err := linkedAccount(accounts, id, r)
		if err != nil {
			return err
		}
		if currency != "" && currency != a.Currency {
			return errors.New("choose accounts in the same currency")
		}
		if r.Date < a.Date {
			return errors.New("a certificate cannot precede either account opening date")
		}
		if a.Subtype == "liability" {
			return errors.New("select a cash balance instead of a liability")
		}
		currency = a.Currency
	}
	return nil
}

func (p CertificatePosition) CheckAccounts(accounts []Record) error {
	return checkCertificateAccounts(p.Record, accounts)
}

func (p CertificatePosition) Visible(accounts []Record, actor, scope string) bool {
	byID := map[string]Record{}
	for _, a := range accounts {
		byID[a.ID] = a
	}
	return accessible(p.Record, actor, scope, byID)
}

func (p CertificatePosition) Funding() CertificateFlow {
	return CertificateFlow{Date: p.Terms.Date, Kind: "funding", Status: "posted", Principal: p.Terms.Amount, PrincipalDelta: p.Terms.Amount,
		Interest: "0", ExpectedInterest: "0", Penalty: "0", Amount: value(p.Terms.Amount).Neg().String()}
}

func certificateDay(day string) time.Time {
	d, _ := time.Parse(time.DateOnly, day)
	return d
}

func calendarMonths(a, b time.Time) int { return (b.Year()-a.Year())*12 + int(b.Month()-a.Month()) }

// Preserve month-end anchoring over renewals. Odd tenors retain the original
// number of calendar days. A renewed fixed or stepped contract repeats its
// original rate schedule relative to the new opening day.
func (p CertificatePosition) repeatDate(day string) string {
	start, end, cycle, at := certificateDay(p.Terms.Date), certificateDay(p.Terms.EndDate), certificateDay(p.Cycle), certificateDay(day)
	term := calendarMonths(start, end)
	offset := calendarMonths(start, at)
	if term > 0 && anchoredMonth(start, term).Equal(end) && anchoredMonth(start, offset).Equal(at) {
		return anchoredMonth(start, calendarMonths(start, cycle)+offset).Format(time.DateOnly)
	}
	return cycle.AddDate(0, 0, int((at.Unix()-start.Unix())/86400)).Format(time.DateOnly)
}

// The full coupon end can fall after maturity on a short final period.
func (p CertificatePosition) fullEnd() time.Time {
	from := p.Cycle
	if p.Record.LastDate > from {
		from = p.Record.LastDate
	}
	anchor := certificateDay(p.Cycle)
	interval := 1
	if p.Record.Frequency == "annual" {
		interval = 12
	}
	months := calendarMonths(anchor, certificateDay(from))
	next := months - months%interval + interval
	start, end := certificateDay(p.Terms.Date), certificateDay(p.Terms.EndDate)
	term := calendarMonths(start, end)
	if term > 0 && anchoredMonth(start, term).Equal(end) {
		return anchoredMonth(start, calendarMonths(start, anchor)+next)
	}
	return anchoredMonth(anchor, next)
}

func (p CertificatePosition) nextDate() string {
	full := p.fullEnd()
	if full.Year() > 9999 {
		return p.Record.EndDate
	}
	return min(full.Format(time.DateOnly), p.Record.EndDate)
}

func accrualDays(from, to time.Time, policy string) int64 {
	if policy == "30E360" {
		return int64(30*calendarMonths(from, to) + min(to.Day(), 30) - min(from.Day(), 30))
	}
	return (to.Unix() - from.Unix()) / 86400
}

// Accrue over [start, end). A rate change takes effect at the start of its
// date. Sum all weighted percentages before rounding once to native units.
func (p CertificatePosition) interest(day string) decimal.Decimal {
	from := max(p.Cycle, p.Record.LastDate)
	rate := p.Terms.Rate
	cursor := from
	weighted := decimal.Zero
	add := func(end string) {
		days := accrualDays(certificateDay(cursor), certificateDay(end), p.Terms.DayCount)
		weighted = weighted.Add(value(rate).Mul(decimal.NewFromInt(days)))
		cursor = end
	}
	for _, step := range p.Terms.Steps {
		effective := p.repeatDate(step.Date)
		if effective >= day {
			break
		}
		if effective > cursor {
			add(effective)
		}
		rate = step.Rate
	}
	add(day)
	divisor := int64(360)
	if p.Terms.DayCount == "actual365" {
		divisor = 365
	}
	if p.Terms.DayCount == "periodic" {
		divisor = accrualDays(certificateDay(from), p.fullEnd(), "periodic")
		if p.Terms.Frequency == "monthly" {
			divisor *= 12
		}
	}
	if p.Terms.Basis == "monthly" {
		weighted = weighted.Mul(decimal.NewFromInt(12))
	}
	return value(p.Record.Amount).Mul(weighted).DivRound(decimal.NewFromInt(divisor*100), Scale(p.Record.Currency))
}

func (p *CertificatePosition) advance(day string, redeem bool, actual, penalty string) (CertificateFlow, error) {
	var event CertificateFlow
	if p.Status != "active" || p.Record.Paused || day < max(p.Cycle, p.Record.LastDate) || day > p.Record.NextDate {
		return event, ErrConflict
	}
	expected := p.interest(day)
	interest := expected
	if actual != "" {
		amount, err := nonnegative("interest", actual, Scale(p.Record.Currency))
		if err != nil {
			return event, err
		}
		interest = value(amount)
	}
	charge, err := nonnegative("penalty", penalty, Scale(p.Record.Currency))
	if err != nil {
		return event, err
	}
	old := value(p.Record.Amount)
	outstanding := old
	matures := day == p.Record.EndDate
	kind := "coupon"
	switch {
	case redeem:
		kind, p.Status, outstanding = "redemption", "redeemed", decimal.Zero
	case matures && !p.Terms.Renew:
		kind, p.Status, outstanding = "maturity", "matured", decimal.Zero
	case p.Terms.Reinvest:
		kind = "reinvestment"
		outstanding = old.Add(interest)
	}
	change := outstanding.Sub(old)
	cash := interest.Sub(change).Sub(value(charge))
	if cash.IsNegative() {
		return event, errors.New("penalty exceeds redemption proceeds")
	}
	if _, err = number(outstanding.String(), Scale(p.Record.Currency)); err != nil {
		return event, errors.New("reinvested principal exceeds the supported amount")
	}
	if _, err = number(interest.String(), Scale(p.Record.Currency)); err != nil {
		return event, errors.New("interest exceeds the supported amount")
	}
	r := &p.Record
	r.Amount, r.LastDate = outstanding.String(), day
	r.Version++
	if p.Status != "active" {
		r.NextDate = ""
	} else {
		if matures {
			kind, p.Cycle = "renewal", day
			r.EndDate = p.repeatDate(p.Terms.EndDate)
			if !validDate(r.EndDate) || r.EndDate <= day {
				return event, errors.New("renewal exceeds the supported date range")
			}
		}
		r.NextDate = p.nextDate()
	}
	return CertificateFlow{Date: day, Kind: kind, Status: "posted", Principal: r.Amount, PrincipalDelta: change.String(), Interest: interest.String(),
		ExpectedInterest: expected.String(), Penalty: charge, Amount: cash.String()}, nil
}

func (p *CertificatePosition) Redeem(today, actual, penalty string) (CertificateFlow, error) {
	next := *p
	event, err := next.advance(today, true, actual, penalty)
	if err == nil {
		*p = next
	}
	return event, err
}

func (p *CertificatePosition) Due(today string) ([]CertificateFlow, error) {
	var rows []CertificateFlow
	for p.Status == "active" && !p.Record.Paused && p.Record.NextDate != "" && p.Record.NextDate <= today {
		next := p.Record.NextDate
		event, err := p.advance(next, false, "", "")
		if err != nil {
			return nil, err
		}
		rows = append(rows, event)
		if p.Record.NextDate != "" && p.Record.NextDate <= next {
			return nil, errors.New("the coupon schedule did not advance")
		}
	}
	return rows, nil
}

func (p CertificatePosition) Forecast() ([]CertificateFlow, error) {
	forecast, err := p.Due(p.Record.EndDate)
	for i := range forecast {
		forecast[i].Status = "projected"
	}
	return forecast, err
}
