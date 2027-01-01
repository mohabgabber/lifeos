// Package finance is the household ledger. The caller serializes writes per
// household and saves both generated entries and schedule cursors atomically.
package finance

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"golang.org/x/text/currency"
)

type GoalChange struct {
	Day     string `json:"day"`
	Amount  string `json:"amount"`
	Opening bool   `json:"opening,omitempty"`
}

// Record stores decimal values as ordinary decimal strings. The API never
// needs to transport an amount through a floating point representation.
type Record struct {
	ID              string       `json:"id"`
	Owner           string       `json:"owner"`
	Version         int          `json:"version"`
	Kind            string       `json:"kind"`
	Name            string       `json:"name"`
	Visibility      string       `json:"visibility"`
	MemberID        string       `json:"memberId,omitempty"`
	Note            string       `json:"note,omitempty"`
	Currency        string       `json:"currency"`
	Amount          string       `json:"amount,omitempty"`
	Date            string       `json:"date,omitempty"`
	EndDate         string       `json:"endDate,omitempty"`
	Subtype         string       `json:"subtype,omitempty"`
	Category        string       `json:"category,omitempty"`
	Shop            string       `json:"shop,omitempty"`
	Rail            string       `json:"rail,omitempty"`
	AccountID       string       `json:"accountId,omitempty"`
	ToID            string       `json:"toId,omitempty"`
	ToAmount        string       `json:"toAmount,omitempty"`
	DocumentID      string       `json:"documentId,omitempty"`
	Quantity        string       `json:"quantity,omitempty"`
	Weight          string       `json:"weight,omitempty"`
	WeightUnit      string       `json:"weightUnit,omitempty"`
	MetalBasis      string       `json:"metalBasis,omitempty"`
	MetalPriceType  string       `json:"metalPriceType,omitempty"`
	ReferencePrice  string       `json:"referencePrice,omitempty"`
	SpotPrice       string       `json:"spotPrice,omitempty"`
	QuoteDate       string       `json:"quoteDate,omitempty"`
	AcquisitionFees string       `json:"acquisitionFees,omitempty"`
	Workmanship     string       `json:"workmanship,omitempty"`
	ResaleDeduction string       `json:"resaleDeduction,omitempty"`
	Price           string       `json:"price,omitempty"`
	Purity          string       `json:"purity,omitempty"`
	Ticker          string       `json:"ticker,omitempty"`
	Market          string       `json:"market,omitempty"`
	Cost            string       `json:"cost,omitempty"`
	Rate            string       `json:"rate,omitempty"`
	Basis           string       `json:"basis,omitempty"`
	Frequency       string       `json:"frequency,omitempty"`
	Paused          bool         `json:"paused,omitempty"`
	Blocked         bool         `json:"blocked,omitempty"`
	GoalHistory     []GoalChange `json:"goalHistory,omitempty"`
	GoalArt         string       `json:"goalArt,omitempty"`
	Saved           string       `json:"saved,omitempty"`
	Provider        string       `json:"provider,omitempty"`
	DisplayOrder    int          `json:"displayOrder,omitempty"`
	Archived        bool         `json:"archived,omitempty"`
	HasHistory      bool         `json:"hasHistory,omitempty"`
	CreditLimit     string       `json:"creditLimit,omitempty"`
	JournalKind     string       `json:"journalKind,omitempty"`
	Subcategory     string       `json:"subcategory,omitempty"`
	Tags            []string     `json:"tags,omitempty"`
	Rollover        string       `json:"rollover,omitempty"`
	StartMonth      string       `json:"startMonth,omitempty"`
	Threshold       int          `json:"threshold,omitempty"`

	// Server-owned recurrence metadata. LastDate also remembers days skipped
	// while paused, even if the user later edits or deletes a generated entry.
	NextDate        string `json:"nextDate,omitempty"`
	LastDate        string `json:"lastDate,omitempty"`
	SourceID        string `json:"sourceId,omitempty"`
	RecurringOrigin bool   `json:"recurringOrigin,omitempty"`

	// An exception belongs to exactly one intended date. An empty amount on
	// that date skips it. Ordinary record edits cannot set these fields.
	ExceptionDate   string             `json:"exceptionDate,omitempty"`
	ExceptionAmount string             `json:"exceptionAmount,omitempty"`
	Exceptions      []OccurrenceChange `json:"exceptions,omitempty"`
	FutureDate      string             `json:"futureDate,omitempty"`
	FutureAmount    string             `json:"futureAmount,omitempty"`
	TimeZone        string             `json:"timeZone,omitempty"`
	ReminderDays    int                `json:"reminderDays,omitempty"`
	ReminderEnabled bool               `json:"reminderEnabled,omitempty"`
}

var (
	ErrNotFound = errors.New("record not found")
	ErrConflict = errors.New("record changed, reload and retry")
)

func ValidCurrency(code string) bool {
	if len(code) != 3 || code == "XXX" || code == "XTS" || strings.ToUpper(code) != code {
		return false
	}
	_, err := currency.ParseISO(code)
	return err == nil
}

// Scale uses standard rather than cash rounding to support bank balances.
func Scale(code string) int32 {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return 2
	}
	digits, _ := currency.Standard.Rounding(unit)
	return int32(digits)
}

// Bound precision and disallow exponent notation before decimal operations.
// Trailing zeroes are harmless when a currency has fewer minor units.
func number(s string, digits int32) (decimal.Decimal, error) {
	invalid := errors.New("invalid decimal")
	if len(s) == 0 || len(s) > 40 {
		return decimal.Zero, invalid
	}
	unsigned := strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(unsigned, ".")
	if whole == "" || len(whole) > 15 || len(strings.TrimRight(frac, "0")) > int(digits) {
		return decimal.Zero, invalid
	}
	for _, c := range whole + frac {
		if c < '0' || c > '9' {
			return decimal.Zero, invalid
		}
	}
	return decimal.NewFromString(s)
}

func ParseRate(s string) error {
	rate, err := number(s, 12)
	if err != nil || !rate.IsPositive() {
		return errors.New("rate must be positive with up to 12 decimal places")
	}
	return nil
}

// Only use this after validation, on records from the ledger.
func value(s string) decimal.Decimal {
	n, _ := decimal.NewFromString(s)
	return n
}

func validDate(s string) bool {
	t, err := time.Parse(time.DateOnly, s)
	return err == nil && t.Year() >= 1900
}

func validText(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) == -1
}

// ValidLabel accepts the empty string for optional fields. Required labels
// must also be checked for content after trimming whitespace.
func ValidLabel(s string, max int) bool {
	return validText(s, max) && !strings.ContainsAny(s, "\t\r\n\u2028\u2029")
}

func ValidTags(input []string) ([]string, error) {
	if len(input) > 12 {
		return nil, errors.New("use up to 12 tags")
	}
	var result []string
	for _, tag := range input {
		tag = strings.TrimSpace(tag)
		if tag == "" || !ValidLabel(tag, 40) {
			return nil, errors.New("use a single line of 1 to 40 characters per tag")
		}
		for _, existing := range result {
			if strings.EqualFold(tag, existing) {
				return nil, errors.New("choose distinct tags")
			}
		}
		result = append(result, tag)
	}
	return result, nil
}

func positive(label, s string, digits int32) (string, error) {
	n, err := number(s, digits)
	if err != nil || !n.IsPositive() {
		return "", fmt.Errorf("%s must be positive with up to %d decimal places", label, digits)
	}
	return n.String(), nil
}

func nonnegative(label, s string, digits int32) (string, error) {
	if s == "" {
		return "0", nil
	}
	n, err := number(s, digits)
	if err != nil || n.IsNegative() {
		return "", fmt.Errorf("%s must be zero or positive with up to %d decimal places", label, digits)
	}
	return n.String(), nil
}
