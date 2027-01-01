package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/shopspring/decimal"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
)

// Use the same account ownership, sharing, date, and currency validation as
// the existing ledger. Derive all compatibility rows and the posted payload
// from the validated values, not the request.
func BuildJournal(in financemodel.JournalInput, id string, st State, accounts []finance.Record, today string) (financemodel.JournalBody, []finance.Record, error) {
	var b financemodel.JournalBody
	if in.Direction != "" && in.Kind != "adjustment" {
		return b, nil, platform.Bad("Only adjustments can specify a direction")
	}
	if len(in.Splits) != 0 {
		if (in.Kind != "expense" && in.Kind != "income") || len(in.Splits) < 2 || len(in.Splits) > 20 {
			return b, nil, platform.Bad("Split an expense or income into 2 to 20 categories")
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
			return b, nil, platform.Bad("Choose increase or decrease for an adjustment")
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
		return b, nil, platform.Bad("Choose income, expense, transfer, fee, refund or adjustment")
	}
	if kind != "transfer" && (in.ToID != "" || in.ToAmount != "" || in.Fee != "") {
		return b, nil, platform.Bad("Only transfers can include a destination or a separate fee")
	}
	if in.Date > today {
		return b, nil, platform.Bad("Use a schedule for future payments")
	}
	members := map[string]bool{}
	for _, m := range st.Members {
		members[m.ID] = !m.Disabled
	}
	projectionID := financemodel.JournalPartID(id, 0)
	input := finance.Record{
		Kind: kind, Name: in.Name, AccountID: in.AccountID, ToID: in.ToID,
		Amount: in.Amount, ToAmount: in.ToAmount, Currency: in.Currency, Date: in.Date,
		Note: in.Note, Category: in.Category, Shop: in.Shop, Rail: in.Rail, DocumentID: in.DocumentID,
		Visibility: in.Visibility, MemberID: in.MemberID, Tags: in.Tags, Subcategory: in.Subcategory,
	}
	rows, err := finance.Mutate(accounts, st.Me.ID, st.Currency, http.MethodPost, projectionID, input, members)
	if err != nil {
		return b, nil, platform.Bad(err.Error())
	}
	main := &rows[len(accounts)]
	main.JournalKind = in.Kind
	b.JournalInput = financemodel.JournalInput{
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
				return b, nil, platform.Bad("Each split needs a category up to 100 characters")
			}
			input.Amount, input.Category, input.Subcategory = part.Amount, part.Category, part.Subcategory
			checked, err := finance.Mutate(accounts, st.Me.ID, st.Currency, http.MethodPost, financemodel.JournalPartID(id, i), input, members)
			if err != nil {
				return b, nil, platform.Bad(err.Error())
			}
			item := checked[len(accounts)]
			item.JournalKind = in.Kind
			parts = append(parts, item)
			part.Amount, part.Subcategory = item.Amount, item.Subcategory
			b.Splits = append(b.Splits, part)
			sum = sum.Add(decimal.RequireFromString(item.Amount))
		}
		if !sum.Equal(decimal.RequireFromString(b.Amount)) {
			return b, nil, platform.Bad("The split amounts must add up to the transaction amount")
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
		if in.Fee != "" && !financemodel.JournalZeroFee(in.Fee) {
			fee := finance.Record{Kind: "expense", Name: "Transfer fee", AccountID: main.AccountID, Amount: in.Fee,
				Date: main.Date, Category: "Fees", Visibility: main.Visibility, MemberID: main.MemberID}
			rows, err = finance.Mutate(rows, st.Me.ID, st.Currency, http.MethodPost, projectionID+".fee", fee, members)
			if err != nil {
				return b, nil, platform.Bad("Enter a nonnegative transfer fee in the source currency")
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

func JournalRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	register("GET /api/v1/finance/transactions", platform.BindEndpoint(s, journalRequest))
	register("POST /api/v1/finance/transactions", platform.BindEndpoint(s, journalRequest))
	register("POST /api/v1/finance/transactions/{id}/reverse", platform.BindEndpoint(s, journalRequest))
	register("POST /api/v1/finance/transactions/status", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return journalOperation(s, r, true)
	})
}

func journalRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	return journalOperation(s, r, false)
}

func journalOperation(s *platform.Server, r *http.Request, statusOnly bool) (any, error) {
	if device := r.Header.Get("X-LifeOS-Device"); device != "" && device != platform.DeviceID(platform.SessionDigest(r)) {
		return nil, platform.Problem{Code: 409, Text: "The pending transaction belongs to a different sign-in"}
	}
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Match the legacy writer lock order, including account sharing changes
	// and member revocation. Account locks follow in sorted ID order.
	write := r.Method == http.MethodPost
	st, err := LoadState(ctx, tx, r, write && !statusOnly)
	if err != nil {
		return nil, err
	}
	if !write {
		page, err := financemodel.ListJournal(ctx, tx, r, st.Me.ID)
		if err != nil {
			return nil, err
		}
		return page, tx.Commit()
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) == 0 || len(key) > 256 {
		return nil, platform.Bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var in financemodel.JournalInput
	reverse := r.PathValue("id")
	if reverse == "" {
		if err = platform.Decode(r, &in); err != nil {
			return nil, err
		}
	} else if r.ContentLength != 0 {
		if err = platform.Decode(r, &struct{}{}); err != nil {
			return nil, err
		}
	}
	payload, _ := json.Marshal(in)
	fingerprint := platform.Digest(reverse + "\x00" + string(payload))
	keyHash := platform.Digest(key)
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
			return nil, platform.Problem{Code: 409, Text: "Request key already used for another transaction"}
		}
		return map[string]any{"ok": true, "id": id}, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	id = platform.RandomID()
	var body financemodel.JournalBody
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
			return nil, platform.Problem{Code: 409, Text: "This transaction has already been reversed or is a reversal"}
		}
		if err = json.Unmarshal(raw, &body); err != nil {
			return nil, err
		}
		in = body.JournalInput
	}
	accounts, err := financemodel.JournalAccounts(ctx, tx, st.Me.ID, in.AccountID, in.ToID)
	if err != nil {
		return nil, err
	}
	var projected []finance.Record
	today := time.Now().In(s.Zone).Format(time.DateOnly)
	if reverse == "" {
		// A receipt may change between reconnecting and posting. Verify the original
		// version under a row lock after the idempotency lookup. Older clients send
		// only an ID, which continues to require ownership.
		pinned := in.DocumentRevision != 0 || in.DocumentSHA256 != ""
		if pinned && (in.DocumentID == "" || in.DocumentRevision < 1 || len(in.DocumentSHA256) != 64) {
			return nil, platform.Bad("Check the receipt reference")
		}
		if in.DocumentID != "" {
			var revision int
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT revision,sha256 FROM uploads WHERE id=$1 AND owner=$2 FOR SHARE", in.DocumentID, st.Me.ID).Scan(&revision, &hash); err != nil {
				return nil, err
			}
			if pinned && (in.DocumentRevision != revision || in.DocumentSHA256 != hash) {
				return nil, platform.Problem{Code: 409, Text: "The receipt changed. Review it before posting."}
			}
		}
		body, projected, err = BuildJournal(in, id, st, accounts, today)
		if err != nil {
			return nil, err
		}
		if body.Kind == "expense" && body.DocumentID != "" {
			if err = financemodel.GuardReviewedReceipt(ctx, tx, st.Me.ID, "", body.DocumentID, body.AccountID, body.Currency, body.Date, body.Amount, in.ReceiptMatches); err != nil {
				return nil, err
			}
		}
	}
	legs := body.Postings()
	if err = financemodel.CheckJournalDebits(ctx, tx, accounts, legs, reverse != "", body.Date, today); err != nil {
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
		projections := []string{financemodel.JournalPartID(reverse, 0)}
		for i := 1; i < len(body.Splits); i++ {
			projections = append(projections, financemodel.JournalPartID(reverse, i))
		}
		if body.Fee != "" {
			projections = append(projections, projections[0]+".fee")
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM entries WHERE id=ANY($1) AND owner=$2`, projections, st.Me.ID)
		if err != nil {
			return nil, err
		}
		if count, err := res.RowsAffected(); err != nil || count != int64(len(projections)) {
			return nil, platform.Problem{Code: 409, Text: "Journal activity needs reconciliation"}
		}
	}
	return map[string]any{"ok": true, "id": id}, tx.Commit()
}
