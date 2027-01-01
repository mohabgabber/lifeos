package model

import (
	"context"
	"database/sql"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"regexp"
	"strings"
	"time"
)

const ReceiptsSchema = `
ALTER TABLE uploads ADD COLUMN IF NOT EXISTS sha256 text GENERATED ALWAYS AS (encode(sha256(data),'hex')) STORED;
ALTER TABLE uploads ADD COLUMN IF NOT EXISTS revision integer NOT NULL DEFAULT 1 CHECK (revision>0);
ALTER TABLE uploads ADD COLUMN IF NOT EXISTS review jsonb;
CREATE INDEX IF NOT EXISTS uploads_by_checksum ON uploads(owner,sha256);
CREATE TABLE IF NOT EXISTS upload_versions (
  document_id text REFERENCES uploads(id) ON DELETE CASCADE,
  revision integer NOT NULL, name text NOT NULL, data bytea NOT NULL, mime text NOT NULL,
  sha256 text NOT NULL, review jsonb, replaced_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (document_id,revision)
);
CREATE INDEX IF NOT EXISTS journal_document ON finance_journal((body->>'documentId'));
CREATE INDEX IF NOT EXISTS entry_document ON entries((body->>'documentId'));
CREATE OR REPLACE FUNCTION protect_posted_document() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS(SELECT FROM finance_journal WHERE body->>'documentId'=OLD.id) THEN
    RAISE EXCEPTION 'Posted attachments are immutable' USING ERRCODE='PJT01';
  END IF;
  IF TG_OP='DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER protect_posted_document BEFORE UPDATE OR DELETE ON uploads
  FOR EACH ROW EXECUTE FUNCTION protect_posted_document();
`

type ReceiptItem struct {
	Name   string `json:"name"`
	Amount string `json:"amount"`
}

type ReceiptFields struct {
	Category string        `json:"category,omitempty"`
	Merchant string        `json:"merchant"`
	Date     string        `json:"date"`
	Currency string        `json:"currency"`
	Items    []ReceiptItem `json:"items"`
	Subtotal string        `json:"subtotal"`
	Discount string        `json:"discount"`
	Tax      string        `json:"tax"`
	Tip      string        `json:"tip"`
	Total    string        `json:"total"`
}

type Receipt struct {
	ReceiptFields
	Amount        string   `json:"amount"` // Original clients use amount for the printed total.
	Text          string   `json:"text"`
	ComputedTotal string   `json:"computedTotal"`
	ItemSum       string   `json:"itemSum"`
	Confidence    string   `json:"confidence"`
	Warnings      []string `json:"warnings"`
	Missing       []string `json:"missing"`
	Mismatch      bool     `json:"mismatch"`
	Duplicate     bool     `json:"duplicate"`
}

type ReceiptInput struct {
	ReceiptFields
	SHA256          string `json:"sha256"`
	Revision        int    `json:"revision"`
	ConfirmMismatch bool   `json:"confirmMismatch"`
}

func SameReceiptTotal(a, b Receipt) bool {
	x, err := decimal.NewFromString(a.Total)
	if err != nil {
		return false
	}
	y, err := decimal.NewFromString(b.Total)
	return err == nil && x.Equal(y) && (a.Currency == "" || b.Currency == "" || a.Currency == b.Currency)
}

func ReceiptQuality(r Receipt) int {
	score := 4 - len(r.Missing) - len(r.Warnings)
	if r.Total != "" {
		score += 24
	}
	if !r.Mismatch && r.ComputedTotal != "" && r.Total != "" {
		score += 12
	}
	if r.Date != "" {
		score += 2
	}
	if r.Subtotal != "" {
		score++
	}
	score += min(len(r.Items), 4)
	return score
}

var receiptValue = regexp.MustCompile(`^[0-9]{1,15}(?:\.[0-9]{1,4})?$`)

func validReceiptValue(value, currency string, allowZero bool) bool {
	if !receiptValue.MatchString(value) {
		return false
	}
	n, err := decimal.NewFromString(value)
	if err != nil || (!allowZero && !n.IsPositive()) {
		return false
	}
	return currency == "" || n.Equal(n.Round(finance.Scale(currency)))
}

func ValidateReview(in ReceiptInput) (Receipt, error) {
	draft := Receipt{ReceiptFields: in.ReceiptFields}
	draft.Merchant = strings.TrimSpace(draft.Merchant)
	draft.Category = strings.TrimSpace(draft.Category)
	if !finance.ValidLabel(draft.Category, 100) {
		return draft, platform.Bad("Check the receipt category")
	}
	draft.Currency = strings.ToUpper(strings.TrimSpace(draft.Currency))
	if !finance.ValidLabel(draft.Merchant, 100) || !finance.ValidCurrency(draft.Currency) {
		return draft, platform.Bad("Enter a valid currency and a merchant up to 100 characters")
	}
	if draft.Date != "" {
		if day, err := time.Parse(time.DateOnly, draft.Date); err != nil || day.Year() < 1900 {
			return draft, platform.Bad("Use a valid receipt date")
		}
	}
	if !validReceiptValue(draft.Total, draft.Currency, false) {
		return draft, platform.Bad("Enter a positive receipt total in the selected currency")
	}
	for _, value := range []string{draft.Subtotal, draft.Tax, draft.Tip, draft.Discount} {
		if value != "" && !validReceiptValue(value, draft.Currency, true) {
			return draft, platform.Bad("Use nonnegative receipt amounts in the selected currency")
		}
	}
	if len(draft.Items) > 200 {
		return draft, platform.Bad("Review up to 200 receipt items")
	}
	for i := range draft.Items {
		item := &draft.Items[i]
		item.Name = strings.TrimSpace(item.Name)
		if item.Name == "" || !finance.ValidLabel(item.Name, 160) || !validReceiptValue(item.Amount, draft.Currency, false) {
			return draft, platform.Bad("Each item needs a name and positive amount in the selected currency")
		}
	}
	draft.Reconcile()
	if draft.Mismatch && !in.ConfirmMismatch {
		return draft, platform.Bad("Check the receipt totals or confirm the discrepancy")
	}
	return draft, nil
}

// Completeness and arithmetic consistency are review cues, not a probability
// from the OCR engine. A computed amount never replaces the printed total.
func (r *Receipt) Reconcile() {
	if r.Items == nil {
		r.Items = []ReceiptItem{}
	}
	if r.Warnings == nil {
		r.Warnings = []string{}
	}
	r.Amount = r.Total
	r.Missing = []string{}
	for _, field := range []struct{ name, value string }{{"merchant", r.Merchant}, {"date", r.Date}, {"currency", r.Currency}, {"total", r.Total}} {
		if field.value == "" {
			r.Missing = append(r.Missing, field.name)
		}
	}
	format := func(v decimal.Decimal) string {
		if r.Currency == "" {
			return v.String()
		}
		return v.StringFixed(finance.Scale(r.Currency))
	}
	itemSum := decimal.Zero
	for _, item := range r.Items {
		itemSum = itemSum.Add(decimal.RequireFromString(item.Amount))
	}
	if len(r.Items) > 0 {
		r.ItemSum = format(itemSum)
	}
	if r.Subtotal != "" || len(r.Items) > 0 {
		computed := itemSum
		if r.Subtotal != "" {
			computed = decimal.RequireFromString(r.Subtotal)
			if len(r.Items) > 0 && !computed.Equal(itemSum) {
				r.Mismatch = true
				r.Warnings = append(r.Warnings, "Item amounts do not add up to the subtotal.")
			}
		}
		for _, field := range []string{r.Tax, r.Tip} {
			if field != "" {
				computed = computed.Add(decimal.RequireFromString(field))
			}
		}
		if r.Discount != "" {
			computed = computed.Sub(decimal.RequireFromString(r.Discount))
		}
		r.ComputedTotal = format(computed)
		if r.Total != "" && !computed.Equal(decimal.RequireFromString(r.Total)) {
			r.Mismatch = true
			r.Warnings = append(r.Warnings, "The subtotal, tax, tip and discount do not match the printed total.")
		}
	}
	switch {
	case r.Mismatch || r.Total == "" || len(r.Missing) > 2 || len(r.Warnings) > 0:
		r.Confidence = "low"
	case len(r.Missing) == 0 && r.ComputedTotal != "":
		r.Confidence = "high"
	default:
		r.Confidence = "medium"
	}
}

// A review makes a document a receipt. An ordinary uploaded attachment can
// still be reused. The household writer lock serializes CSV, journal and
// legacy changes. An explicit "separate expense" decision acknowledges only
// rows actually shown to the member, never later statement imports.
func GuardReviewedReceipt(ctx context.Context, tx *sql.Tx, owner, current, doc, account, currency, date, amount string, acknowledged []string) error {
	if doc == "" {
		return nil
	}
	if len(acknowledged) > 100 {
		return platform.Bad("Review matching expenses before continuing")
	}
	var reviewed bool
	var checksum string
	if err := tx.QueryRowContext(ctx, `SELECT review IS NOT NULL AND review <> 'null'::jsonb,sha256 FROM uploads WHERE owner=$1 AND id=$2 FOR SHARE`, owner, doc).Scan(&reviewed, &checksum); err != nil {
		return err
	}
	if !reviewed {
		return nil
	}
	var linked bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT FROM entries e JOIN uploads u ON u.owner=e.owner AND u.id=e.body->>'documentId'
 WHERE e.owner=$1 AND e.id<>$2 AND u.sha256=$3 AND e.body->>'kind'='expense')`, owner, current, checksum).Scan(&linked); err != nil {
		return err
	}
	if linked {
		return platform.Problem{Code: 409, Text: "This receipt is already attached to an expense. Open the existing transaction."}
	}
	// Attaching to an existing expense does not add a debit.
	if current != "" {
		return nil
	}
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return platform.Bad("Check the receipt date")
	}
	if acknowledged == nil {
		acknowledged = []string{}
	}
	var unseen bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM entries
 WHERE owner=$1 AND body->>'kind'='expense' AND body->>'accountId'=$2 AND body->>'currency'=$3
 AND body->>'date' BETWEEN $4 AND $5 AND (body->>'amount')::numeric=$6::numeric
 AND NOT(id=ANY($7::text[])))`, owner, account, currency, day.AddDate(0, 0, -2).Format(time.DateOnly), day.AddDate(0, 0, 2).Format(time.DateOnly), amount, acknowledged).Scan(&unseen)
	if err != nil {
		return err
	}
	if unseen {
		return platform.Problem{Code: 409, Text: "An expense matches this amount near the receipt date. Refresh and review the existing transaction first."}
	}
	return nil
}

func DuplicateReceipt(ctx context.Context, tx *sql.Tx, owner, id string, draft *Receipt) error {
	if draft.Total == "" || draft.Date == "" {
		return nil
	}
	day, err := time.Parse(time.DateOnly, draft.Date)
	if err != nil {
		return nil
	}
	return tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM entries
		WHERE owner=$1 AND body->>'kind'='expense' AND body->>'date' BETWEEN $2 AND $3 AND ($4='' OR body->>'currency'=$4)
		AND (body->>'amount')::numeric=$5::numeric)`, owner, day.AddDate(0, 0, -2).Format(time.DateOnly), day.AddDate(0, 0, 2).Format(time.DateOnly), draft.Currency, draft.Total).Scan(&draft.Duplicate)
}

// Hold the household writer lock before this check. A simultaneous journal
// posting and a replacement then observe a consistent document revision.
func EditableDocument(ctx context.Context, tx *sql.Tx, owner, id string) (Document, error) {
	d := Document{ID: id, Owner: owner}
	var posted bool
	err := tx.QueryRowContext(ctx, `SELECT sha256,revision,review,
		EXISTS(SELECT FROM finance_journal WHERE body->>'documentId'=$1) OR
		EXISTS(SELECT FROM entries WHERE body->>'subtype' IN ('funded','brokerage') AND body->>'documentId'=$1)
		FROM uploads WHERE id=$1 AND owner=$2 FOR UPDATE`, id, owner).Scan(&d.SHA256, &d.Revision, &d.Review, &posted)
	if err != nil {
		return d, err
	}
	if posted {
		return d, platform.Problem{Code: 409, Text: "A posted transaction keeps its original document"}
	}
	return d, nil
}
