package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"lifeos/internal/finance"
	"github.com/shopspring/decimal"
)

//go:embed journal.sql
var journalSchema string

type journalSplit struct {
	Category    string `json:"category"`
	Subcategory string `json:"subcategory,omitempty"`
	Amount      string `json:"amount"`
}

type journalInput struct {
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
	Splits           []journalSplit `json:"splits,omitempty"`
}

type journalBody struct {
	journalInput
	ToCurrency string `json:"toCurrency,omitempty"`
	// Destination units per source unit. Authoritative amounts are stored
	// independently to preserve even non-terminating applied exchange rates.
	Rate string `json:"rate,omitempty"`
}

type journalTransaction struct {
	journalBody
	ID         string          `json:"id"`
	Owner      string          `json:"owner"`
	PostedAt   time.Time       `json:"postedAt"`
	ReversalOf string          `json:"reversalOf,omitempty"`
	ReversedBy string          `json:"reversedBy,omitempty"`
	CanReverse bool            `json:"canReverse"`
	Postings   json.RawMessage `json:"postings"`
}

type journalLeg struct {
	Bucket, AccountID, Currency string
	Amount                      decimal.Decimal
}

// Validated values only. A refund credits the expense account, rather than
// inventing earnings. Legacy cash activity represents it as an inflow.
func (b journalBody) postings() []journalLeg {
	amount := decimal.RequireFromString(b.Amount)
	account := journalLeg{"account", b.AccountID, b.Currency, amount}
	if len(b.Splits) > 0 {
		// One cash leg, followed by the category legs in input order.
		if b.Kind == "expense" {
			account.Amount = amount.Neg()
		}
		legs := []journalLeg{account}
		for _, split := range b.Splits {
			part := decimal.RequireFromString(split.Amount)
			if b.Kind == "income" {
				part = part.Neg()
			}
			legs = append(legs, journalLeg{b.Kind, "", b.Currency, part})
		}
		return legs
	}
	switch b.Kind {
	case "adjustment":
		if b.Direction == "decrease" {
			account.Amount = amount.Neg()
		}
		return []journalLeg{account, {"adjustment", "", b.Currency, account.Amount.Neg()}}
	case "income", "refund":
		bucket := "income"
		if b.Kind == "refund" {
			bucket = "expense"
		}
		return []journalLeg{account, {bucket, "", b.Currency, amount.Neg()}}
	case "expense", "fee":
		account.Amount = amount.Neg()
		return []journalLeg{account, {b.Kind, "", b.Currency, amount}}
	}
	account.Amount = amount.Neg()
	received := decimal.RequireFromString(b.ToAmount)
	legs := []journalLeg{account, {"account", b.ToID, b.ToCurrency, received}}
	if b.Currency != b.ToCurrency {
		legs = append(legs, journalLeg{"exchange", "", b.Currency, amount}, journalLeg{"exchange", "", b.ToCurrency, received.Neg()})
	}
	if b.Fee != "" {
		fee := decimal.RequireFromString(b.Fee)
		legs = append(legs, journalLeg{"account", b.AccountID, b.Currency, fee.Neg()}, journalLeg{"fee", "", b.Currency, fee})
	}
	return legs
}

// Keep the unsuffixed projection for the first category. Sharing queries
// resolve the journal through that row, including after a permission change.
func journalPartID(id string, index int) string {
	if index == 0 {
		return "journal_" + id
	}
	return "journal_" + id + ".part" + strconv.Itoa(index+1)
}

// Use the same account ownership, sharing, date, and currency validation as
// the existing ledger. Derive all compatibility rows and the posted payload
// from the validated values, not the request.
func buildJournal(in journalInput, id string, st state, accounts []finance.Record, today string) (journalBody, []finance.Record, error) {
	var b journalBody
	if in.Direction != "" && in.Kind != "adjustment" {
		return b, nil, bad("Only adjustments can specify a direction")
	}
	if len(in.Splits) != 0 {
		if (in.Kind != "expense" && in.Kind != "income") || len(in.Splits) < 2 || len(in.Splits) > 20 {
			return b, nil, bad("Split an expense or income into 2 to 20 categories")
		}
		in.Category = "Split"
	}
	kind := in.Kind
	switch kind {
	case "income", "expense", "transfer":
	case "adjustment":
		switch in.Direction {
		case "increase":
			kind = "income"
		case "decrease":
			kind = "expense"
		default:
			return b, nil, bad("Choose increase or decrease for an adjustment")
		}
		if strings.TrimSpace(in.Category) == "" {
			in.Category = "Adjustments"
		}
	case "refund":
		kind = "income"
		if strings.TrimSpace(in.Category) == "" {
			in.Category = "Refunds"
		}
	case "fee":
		kind = "expense"
		if strings.TrimSpace(in.Category) == "" {
			in.Category = "Fees"
		}
	default:
		return b, nil, bad("Choose income, expense, transfer, fee, refund or adjustment")
	}
	if kind != "transfer" && (in.ToID != "" || in.ToAmount != "" || in.Fee != "") {
		return b, nil, bad("Only transfers can include a destination or a separate fee")
	}
	if in.Date > today {
		return b, nil, bad("Use a schedule for future payments")
	}
	members := map[string]bool{}
	for _, m := range st.Members {
		members[m.ID] = !m.Disabled
	}
	projectionID := journalPartID(id, 0)
	input := finance.Record{
		Kind: kind, Name: in.Name, AccountID: in.AccountID, ToID: in.ToID,
		Amount: in.Amount, ToAmount: in.ToAmount, Currency: in.Currency, Date: in.Date,
		Note: in.Note, Category: in.Category, Shop: in.Shop, Rail: in.Rail, DocumentID: in.DocumentID,
		Visibility: in.Visibility, MemberID: in.MemberID, Tags: in.Tags, Subcategory: in.Subcategory,
	}
	rows, err := finance.Mutate(accounts, st.Me.ID, st.Currency, http.MethodPost, projectionID, input, members)
	if err != nil {
		return b, nil, bad(err.Error())
	}
	main := &rows[len(accounts)]
	main.JournalKind = in.Kind
	b.journalInput = journalInput{
		Kind: in.Kind, Name: main.Name, AccountID: main.AccountID, ToID: main.ToID,
		Amount: main.Amount, ToAmount: main.ToAmount, Currency: main.Currency, Date: main.Date,
		Note: main.Note, Category: main.Category, Shop: main.Shop, Rail: main.Rail, DocumentID: main.DocumentID,
		Visibility: main.Visibility, MemberID: main.MemberID,
		Direction: in.Direction, Subcategory: main.Subcategory, Tags: main.Tags,
	}
	if len(in.Splits) > 0 {
		// Validate every component with the same currency and permissions as
		// a standalone posting. Replace the total projection with the parts.
		parts := make([]finance.Record, 0, len(in.Splits))
		sum := decimal.Zero
		for i, part := range in.Splits {
			part.Category = strings.TrimSpace(part.Category)
			if part.Category == "" || !finance.ValidLabel(part.Category, 100) {
				return b, nil, bad("Each split needs a category up to 100 characters")
			}
			input.Amount, input.Category, input.Subcategory = part.Amount, part.Category, part.Subcategory
			checked, err := finance.Mutate(accounts, st.Me.ID, st.Currency, http.MethodPost, journalPartID(id, i), input, members)
			if err != nil {
				return b, nil, bad(err.Error())
			}
			item := checked[len(accounts)]
			item.JournalKind = in.Kind
			parts = append(parts, item)
			part.Amount, part.Subcategory = item.Amount, item.Subcategory
			b.Splits = append(b.Splits, part)
			sum = sum.Add(decimal.RequireFromString(item.Amount))
		}
		if !sum.Equal(decimal.RequireFromString(b.Amount)) {
			return b, nil, bad("The split amounts must add up to the transaction amount")
		}
		return b, parts, nil
	}
	if kind == "transfer" {
		for _, a := range accounts {
			if a.ID == main.ToID {
				b.ToCurrency = a.Currency
			}
		}
		b.Rate = decimal.RequireFromString(main.ToAmount).DivRound(decimal.RequireFromString(main.Amount), 24).String()
		if in.Fee != "" && !journalZeroFee(in.Fee) {
			fee := finance.Record{Kind: "expense", Name: "Transfer fee", AccountID: main.AccountID, Amount: in.Fee,
				Date: main.Date, Category: "Fees", Visibility: main.Visibility, MemberID: main.MemberID}
			rows, err = finance.Mutate(rows, st.Me.ID, st.Currency, http.MethodPost, projectionID+".fee", fee, members)
			if err != nil {
				return b, nil, bad("Enter a nonnegative transfer fee in the source currency")
			}
			f := &rows[len(rows)-1]
			// Narrow sharing on both projections when either account
			// becomes private. The fee itself is charged only at source.
			f.ToID = main.ToID
			f.JournalKind, f.Tags = "fee", main.Tags
			b.Fee = f.Amount
		}
	}
	return b, rows[len(accounts):], nil
}

func journalZeroFee(s string) bool {
	if len(s) > 40 || !strings.HasPrefix(s, "0") || strings.Count(s, ".") > 1 {
		return false
	}
	return strings.Trim(s, "0.") == ""
}

func (s *server) journalRoutes(register func(string, endpoint)) {
	register("GET /api/v1/finance/transactions", s.journalRequest)
	register("POST /api/v1/finance/transactions", s.journalRequest)
	register("POST /api/v1/finance/transactions/{id}/reverse", s.journalRequest)
	register("POST /api/v1/finance/transactions/status", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.journalOperation(r, true)
	})
}

func (s *server) journalRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.journalOperation(r, false)
}

func (s *server) journalOperation(r *http.Request, statusOnly bool) (any, error) {
	if device := r.Header.Get("X-LifeOS-Device"); device != "" && device != deviceID(sessionDigest(r)) {
		return nil, problem{409, "The pending transaction belongs to a different sign-in"}
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Match the legacy writer lock order, including account sharing changes
	// and member revocation. Account locks follow in sorted ID order.
	write := r.Method == http.MethodPost
	st, err := loadState(ctx, tx, r, write && !statusOnly)
	if err != nil {
		return nil, err
	}
	if !write {
		page, err := listJournal(ctx, tx, r, st.Me.ID)
		if err != nil {
			return nil, err
		}
		return page, tx.Commit()
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) == 0 || len(key) > 256 {
		return nil, bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var in journalInput
	reverse := r.PathValue("id")
	if reverse == "" {
		if err = decode(r, &in); err != nil {
			return nil, err
		}
	} else if r.ContentLength != 0 {
		if err = decode(r, &struct{}{}); err != nil {
			return nil, err
		}
	}
	payload, _ := json.Marshal(in)
	fingerprint := digest(reverse + "\x00" + string(payload))
	keyHash := digest(key)
	var old, id string
	err = tx.QueryRowContext(ctx, `SELECT id,fingerprint FROM finance_journal WHERE owner=$1 AND key_hash=$2`, st.Me.ID, keyHash).Scan(&id, &old)
	// A status check is a snapshot, never a reservation. A pending request
	// can arrive later, so edited retries still have to reuse this key.
	if statusOnly {
		status := "unposted"
		switch {
		case err == nil && old == fingerprint:
			status = "posted"
		case err == nil:
			status = "different"
		case !errors.Is(err, sql.ErrNoRows):
			return nil, err
		}
		return map[string]string{"status": status}, tx.Commit()
	}
	if err == nil {
		if old != fingerprint {
			return nil, problem{409, "Request key already used for another transaction"}
		}
		return map[string]any{"ok": true, "id": id}, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	id = randomID()
	var body journalBody
	if reverse != "" {
		var raw []byte
		var linked bool
		err = tx.QueryRowContext(ctx, `SELECT body,reversal_of IS NOT NULL OR EXISTS(
          SELECT FROM finance_journal WHERE reversal_of=$1)
          FROM finance_journal WHERE id=$1 AND owner=$2 FOR UPDATE`, reverse, st.Me.ID).Scan(&raw, &linked)
		if err != nil {
			return nil, err
		}
		if linked {
			return nil, problem{409, "This transaction has already been reversed or is a reversal"}
		}
		if err = json.Unmarshal(raw, &body); err != nil {
			return nil, err
		}
		in = body.journalInput
	}
	accounts, err := journalAccounts(ctx, tx, st.Me.ID, in.AccountID, in.ToID)
	if err != nil {
		return nil, err
	}
	var projected []finance.Record
	today := time.Now().In(s.zone).Format(time.DateOnly)
	if reverse == "" {
		// A receipt may change between reconnecting and posting. Verify the original
		// version under a row lock after the idempotency lookup. Older clients send
		// only an ID, which continues to require ownership.
		pinned := in.DocumentRevision != 0 || in.DocumentSHA256 != ""
		if pinned && (in.DocumentID == "" || in.DocumentRevision < 1 || len(in.DocumentSHA256) != 64) {
			return nil, bad("Check the receipt reference")
		}
		if in.DocumentID != "" {
			var revision int
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT revision,sha256 FROM uploads WHERE id=$1 AND owner=$2 FOR SHARE", in.DocumentID, st.Me.ID).Scan(&revision, &hash); err != nil {
				return nil, err
			}
			if pinned && (in.DocumentRevision != revision || in.DocumentSHA256 != hash) {
				return nil, problem{409, "The receipt changed. Review it before posting."}
			}
		}
		body, projected, err = buildJournal(in, id, st, accounts, today)
		if err != nil {
			return nil, err
		}
		if body.Kind == "expense" && body.DocumentID != "" {
			if err = guardReviewedReceipt(ctx, tx, st.Me.ID, "", body.DocumentID, body.AccountID, body.Currency, body.Date, body.Amount, in.ReceiptMatches); err != nil {
				return nil, err
			}
		}
	}
	legs := body.postings()
	if err = checkJournalDebits(ctx, tx, accounts, legs, reverse != "", body.Date, today); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(body)
	_, err = tx.ExecContext(ctx, `INSERT INTO finance_journal (id,owner,body,reversal_of,key_hash,fingerprint)
       VALUES($1,$2,$3,NULLIF($4,''),$5,$6)`, id, st.Me.ID, raw, reverse, keyHash, fingerprint)
	if err != nil {
		return nil, err
	}
	if reverse == "" {
		for i, p := range legs {
			_, err = tx.ExecContext(ctx, `INSERT INTO finance_posting(journal_id,ordinal,bucket,account_id,currency,amount)
              VALUES($1,$2,$3,NULLIF($4,''),$5,$6)`, id, i+1, p.Bucket, p.AccountID, p.Currency, p.Amount.String())
			if err != nil {
				return nil, err
			}
		}
		raw, _ = json.Marshal(projected)
		_, err = tx.ExecContext(ctx, `INSERT INTO entries(id,owner,body) SELECT e->>'id',e->>'owner',e FROM jsonb_array_elements($1::jsonb) e`, raw)
		if err != nil {
			return nil, err
		}
	} else {
		// Negate stored legs, even if posting logic changes in a later release.
		_, err = tx.ExecContext(ctx, `INSERT INTO finance_posting(journal_id,ordinal,bucket,account_id,currency,amount)
          SELECT $1,ordinal,bucket,account_id,currency,-amount FROM finance_posting WHERE journal_id=$2`, id, reverse)
		if err != nil {
			return nil, err
		}
		projections := []string{journalPartID(reverse, 0)}
		for i := 1; i < len(body.Splits); i++ {
			projections = append(projections, journalPartID(reverse, i))
		}
		if body.Fee != "" {
			projections = append(projections, projections[0]+".fee")
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM entries WHERE id=ANY($1) AND owner=$2`, projections, st.Me.ID)
		if err != nil {
			return nil, err
		}
		if count, err := res.RowsAffected(); err != nil || count != int64(len(projections)) {
			return nil, problem{409, "Journal activity needs reconciliation"}
		}
	}
	return map[string]any{"ok": true, "id": id}, tx.Commit()
}

func journalAccounts(ctx context.Context, tx *sql.Tx, owner, from, to string) ([]finance.Record, error) {
	if from == "" || from == to {
		return nil, bad("Choose an account and a distinct transfer destination")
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
		return nil, missing
	}
	for _, a := range accounts {
		if a.Archived {
			return nil, problem{409, "Restore the archived account before posting or reversing a transaction"}
		}
	}
	return accounts, nil
}

// Include all legacy and posted activity exactly once in the native currency.
// Ordinary balances cannot go negative. Debt can extend to a stated limit.
func checkJournalDebits(ctx context.Context, tx *sql.Tx, accounts []finance.Record, legs []journalLeg, reverse bool, effective, today string) error {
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
				return problem{409, "This posting would exceed the account credit limit"}
			}
			return problem{409, "Insufficient funds for this posting"}
		}
	}
	return nil
}
