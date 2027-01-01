package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"strconv"
	"strings"
	"time"
)

type JournalSplit struct {
	Category    string `json:"category"`
	Subcategory string `json:"subcategory,omitempty"`
	Amount      string `json:"amount"`
}

type JournalInput struct {
	Kind             string         `json:"kind"`
	Name             string         `json:"name"`
	AccountID        string         `json:"accountId"`
	ToID             string         `json:"toId,omitempty"`
	Amount           string         `json:"amount"`
	ToAmount         string         `json:"toAmount,omitempty"`
	Currency         string         `json:"currency,omitempty"`
	Fee              string         `json:"fee,omitempty"`
	Date             string         `json:"date"`
	Note             string         `json:"note,omitempty"`
	Category         string         `json:"category,omitempty"`
	Shop             string         `json:"shop,omitempty"`
	Rail             string         `json:"rail,omitempty"`
	DocumentID       string         `json:"documentId,omitempty"`
	ReceiptMatches   []string       `json:"receiptMatches,omitempty"`
	DocumentRevision int            `json:"documentRevision,omitempty"`
	DocumentSHA256   string         `json:"documentSha256,omitempty"`
	Visibility       string         `json:"visibility,omitempty"`
	MemberID         string         `json:"memberId,omitempty"`
	Direction        string         `json:"direction,omitempty"`
	Subcategory      string         `json:"subcategory,omitempty"`
	Tags             []string       `json:"tags,omitempty"`
	Splits           []JournalSplit `json:"splits,omitempty"`
}

type JournalBody struct {
	JournalInput
	ToCurrency string `json:"toCurrency,omitempty"`
	// Destination units per source unit. Authoritative amounts are stored
	// independently to preserve even non-terminating applied exchange rates.
	Rate string `json:"rate,omitempty"`
}

type JournalTransaction struct {
	JournalBody
	ID         string          `json:"id"`
	Owner      string          `json:"owner"`
	PostedAt   time.Time       `json:"postedAt"`
	ReversalOf string          `json:"reversalOf,omitempty"`
	ReversedBy string          `json:"reversedBy,omitempty"`
	CanReverse bool            `json:"canReverse"`
	Postings   json.RawMessage `json:"postings"`
}

type JournalLeg struct {
	Bucket, AccountID, Currency string
	Amount                      decimal.Decimal
}

// Validated values only. A refund credits the expense account, rather than
// inventing earnings. Legacy cash activity represents it as an inflow.
func (b JournalBody) Postings() []JournalLeg {
	amount := decimal.RequireFromString(b.Amount)
	account := JournalLeg{"account", b.AccountID, b.Currency, amount}
	if len(b.Splits) > 0 {
		// One cash leg, followed by the category legs in input order.
		if b.Kind == "expense" {
			account.Amount = amount.Neg()
		}
		legs := []JournalLeg{account}
		for _, split := range b.Splits {
			part := decimal.RequireFromString(split.Amount)
			if b.Kind == "income" {
				part = part.Neg()
			}
			legs = append(legs, JournalLeg{b.Kind, "", b.Currency, part})
		}
		return legs
	}
	switch b.Kind {
	case "adjustment":
		if b.Direction == "decrease" {
			account.Amount = amount.Neg()
		}
		return []JournalLeg{account, {"adjustment", "", b.Currency, account.Amount.Neg()}}
	case "income", "refund":
		bucket := "income"
		if b.Kind == "refund" {
			bucket = "expense"
		}
		return []JournalLeg{account, {bucket, "", b.Currency, amount.Neg()}}
	case "expense", "fee":
		account.Amount = amount.Neg()
		return []JournalLeg{account, {b.Kind, "", b.Currency, amount}}
	}
	account.Amount = amount.Neg()
	received := decimal.RequireFromString(b.ToAmount)
	legs := []JournalLeg{account, {"account", b.ToID, b.ToCurrency, received}}
	if b.Currency != b.ToCurrency {
		legs = append(legs, JournalLeg{"exchange", "", b.Currency, amount}, JournalLeg{"exchange", "", b.ToCurrency, received.Neg()})
	}
	if b.Fee != "" {
		fee := decimal.RequireFromString(b.Fee)
		legs = append(legs, JournalLeg{"account", b.AccountID, b.Currency, fee.Neg()}, JournalLeg{"fee", "", b.Currency, fee})
	}
	return legs
}

// Keep the unsuffixed projection for the first category. Sharing queries
// resolve the journal through that row, including after a permission change.
func JournalPartID(id string, index int) string {
	if index == 0 {
		return "journal_" + id
	}
	return "journal_" + id + ".part" + strconv.Itoa(index+1)
}

func JournalZeroFee(s string) bool {
	if len(s) > 40 || !strings.HasPrefix(s, "0") || strings.Count(s, ".") > 1 {
		return false
	}
	return strings.Trim(s, "0.") == ""
}

func JournalAccounts(ctx context.Context, tx *sql.Tx, owner, from, to string) ([]finance.Record, error) {
	if from == "" || from == to {
		return nil, platform.Bad("Choose an account and a distinct transfer destination")
	}
	rows, err := tx.QueryContext(ctx, `SELECT body FROM entries WHERE owner=$1 AND body->>'kind'='account' AND id IN ($2,$3) ORDER BY id FOR UPDATE`, owner, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := make([]finance.Record, 0, 2)
	for rows.Next() {
		var a finance.Record
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	expected := 1
	if to != "" {
		expected = 2
	}
	if len(accounts) != expected {
		return nil, platform.Missing
	}
	for _, a := range accounts {
		if a.Archived {
			return nil, platform.Problem{Code: 409, Text: "Restore the archived account before posting or reversing a transaction"}
		}
	}
	return accounts, nil
}

// Include all legacy and posted activity exactly once in the native currency.
// Ordinary balances cannot go negative. Debt can extend to a stated limit.
func CheckJournalDebits(ctx context.Context, tx *sql.Tx, accounts []finance.Record, legs []JournalLeg, reverse bool, effective, today string) error {
	for _, a := range accounts {
		delta := decimal.Zero
		for _, p := range legs {
			if p.AccountID == a.ID {
				delta = delta.Add(p.Amount)
			}
		}
		if reverse {
			delta = delta.Neg()
		}
		if !delta.IsNegative() {
			continue
		}
		minimum := decimal.Zero
		if a.Subtype == "liability" {
			if a.CreditLimit == "" {
				continue
			}
			limit, err := decimal.NewFromString(a.CreditLimit)
			if err != nil {
				return err
			}
			minimum = limit.Neg()
		}
		var flow string
		// A backdated posting must be covered on every affected day. Insert a
		// zero flow on the effective date even if there was no prior activity.
		err := tx.QueryRowContext(ctx, `WITH daily AS (
		  SELECT body->>'date' AS day,sum(CASE
          WHEN body->>'kind'='transfer' AND body->>'toId'=$2 THEN (body->>'toAmount')::numeric
          WHEN body->>'kind'='income' THEN (body->>'amount')::numeric
          ELSE -(body->>'amount')::numeric END) AS amount
          FROM entries WHERE owner=$1 AND body->>'kind' IN ('income','expense','transfer')
          AND (body->>'accountId'=$2 OR (body->>'kind'='transfer' AND body->>'toId'=$2))
          AND body->>'date'<=$4 GROUP BY 1
          UNION ALL SELECT $3::text,0::numeric
        ), running AS (
          SELECT day,sum(amount) OVER (ORDER BY day RANGE UNBOUNDED PRECEDING) AS flow FROM daily
        ) SELECT min(flow)::text FROM running WHERE day>=$3`, a.Owner, a.ID, effective, today).Scan(&flow)
		if err != nil {
			return err
		}
		opening, err := decimal.NewFromString(a.Amount)
		if err != nil {
			return err
		}
		balance, err := decimal.NewFromString(flow)
		if err != nil {
			return err
		}
		if opening.Add(balance).Add(delta).LessThan(minimum) {
			if a.Subtype == "liability" {
				return platform.Problem{Code: 409, Text: "This posting would exceed the account credit limit"}
			}
			return platform.Problem{Code: 409, Text: "Insufficient funds for this posting"}
		}
	}
	return nil
}
