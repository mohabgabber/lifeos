package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"lifeos/internal/finance"
	"github.com/shopspring/decimal"
)

func (s *server) equityRoutes(register func(string, endpoint)) {
	const route = financeRoot + "positions"
	register("POST "+route, s.equityRequest)
	register("GET "+route+"/{id}", s.equityRequest)
	register("POST "+route+"/{id}/events", s.equityRequest)
}

func (s *server) equityRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	write := r.Method == http.MethodPost
	st, err := loadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	owner, id, scope := st.Me.ID, r.PathValue("id"), r.URL.Query().Get("scope")
	if scope != "" && scope != "mine" && scope != "household" {
		return nil, bad("Choose a valid scope")
	}
	if !write {
		book, _, err := loadEquity(ctx, tx, id, owner, scope, false)
		if err != nil {
			return nil, err
		}
		return book, tx.Commit()
	}

	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var opening finance.EquityOpening
	var order finance.EquityOrder
	var input any = &order
	if id == "" {
		input = &opening
	}
	if err = decode(r, input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	fingerprint := digest(r.Pattern + "\x00" + id + "\x00" + string(raw))
	var previous, priorID string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint,position_id FROM finance_equity_event
		WHERE owner=$1 AND key_hash=$2`, owner, digest(key)).Scan(&previous, &priorID)
	if err == nil {
		if previous != fingerprint {
			return nil, problem{409, "Request key already used for a different position event"}
		}
		// A disconnected client can retry after a sale, account closure, or
		// newer event. The existing order must not move money a second time.
		book, _, e := loadEquity(ctx, tx, priorID, owner, "", true)
		if e != nil {
			return nil, e
		}
		return book, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	today := time.Now().In(s.zone).Format(time.DateOnly)
	eventID := "equity_" + randomID()
	var book finance.EquityBook
	var account finance.Record
	if id == "" {
		accounts, e := journalAccounts(ctx, tx, owner, opening.AccountID, "")
		if e != nil {
			return nil, e
		}
		account = accounts[0]
		members := map[string]bool{}
		for _, m := range st.Members {
			members[m.ID] = !m.Disabled
		}
		book, err = finance.OpenEquity(opening, account, members, owner, "equity_"+randomID(), eventID, today)
	} else {
		book, account, err = loadEquity(ctx, tx, id, owner, "", true)
		if err != nil {
			return nil, err
		}
		if account.Archived {
			return nil, problem{409, "Restore this cash account before recording another event"}
		}
		if err = finance.EquityAccount(book.Position, account); err != nil {
			return nil, mutationError(err)
		}
		book, err = book.Post(order, eventID, today)
	}
	if err != nil {
		return nil, mutationError(err)
	}
	event := book.Events[len(book.Events)-1]
	if event.Kind == "buy" && id != "" && book.Position.Kind == "stock" {
		// The ticker recorded at purchase can now belong to a different
		// issuer. Never add a new issuer's shares to the retired FIFO lots.
		resolved, e := resolveEquityListings(ctx, tx, []finance.Record{book.Position}, event.Date, listingLatest)
		if e != nil {
			return nil, e
		}
		if resolved[id].Status == "delisted" {
			return nil, problem{409, "This security was delisted. Use a new position for a different issuer"}
		}
	}
	cash := decimal.RequireFromString(event.Cash)
	if cash.IsNegative() {
		legs := []journalLeg{{Bucket: "account", AccountID: account.ID, Currency: account.Currency, Amount: cash}}
		if err = checkJournalDebits(ctx, tx, []finance.Record{account}, legs, false, event.Date, today); err != nil {
			return nil, err
		}
	}
	if err = saveEquity(ctx, tx, book.Position, event, digest(key), fingerprint); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if event.Kind == "buy" || event.Kind == "reverse" {
		select {
		case s.stockWake <- struct{}{}:
		default:
		}
	}
	return book, nil
}

func loadEquity(ctx context.Context, tx *sql.Tx, id, actor, scope string, ownerOnly bool) (finance.EquityBook, finance.Record, error) {
	var book finance.EquityBook
	var position, account finance.Record
	var stockBody, accountBody []byte
	err := tx.QueryRowContext(ctx, `SELECT p.body,a.body FROM entries p
		JOIN entries a ON a.id=p.body->>'accountId' AND a.owner=p.owner AND a.body->>'kind'='account'
		WHERE p.id=$1 AND p.body->>'kind' IN ('stock','gold','silver') AND p.body->>'subtype'='brokerage'
		AND (NOT $2 OR p.owner=$3)`, id, ownerOnly, actor).Scan(&stockBody, &accountBody)
	if err != nil {
		return book, account, err
	}
	if err = json.Unmarshal(stockBody, &position); err != nil {
		return book, account, err
	}
	if err = json.Unmarshal(accountBody, &account); err != nil {
		return book, account, err
	}
	if !finance.EquityVisible(position, account, actor, scope) {
		return book, account, missing
	}
	rows, err := tx.QueryContext(ctx, `SELECT body FROM finance_equity_event
		WHERE position_id=$1 AND owner=$2 ORDER BY day,seq`, id, position.Owner)
	if err != nil {
		return book, account, err
	}
	defer rows.Close()
	var events []finance.EquityEvent
	for rows.Next() {
		var raw []byte
		var event finance.EquityEvent
		if err = rows.Scan(&raw); err != nil {
			return book, account, err
		}
		if err = json.Unmarshal(raw, &event); err != nil {
			return book, account, err
		}
		events = append(events, event)
	}
	if err = rows.Err(); err != nil {
		return book, account, err
	}
	if len(events) == 0 {
		return book, account, missing
	}
	book, err = finance.EquityHistory(position, events)
	if err == nil && (book.Position.Quantity != position.Quantity || book.Position.Cost != position.Cost) {
		err = errors.New("position projection differs from equity history")
	}
	return book, account, err
}

func equityCash(r finance.Record, event finance.EquityEvent) finance.Record {
	net := decimal.RequireFromString(event.Cash)
	row := finance.Record{ID: event.ID + ".cash", SourceID: r.ID, Owner: r.Owner, Version: 1, AccountID: r.AccountID, Currency: r.Currency,
		Date: event.Date, Amount: net.Abs().String(), Visibility: r.Visibility, MemberID: r.MemberID, JournalKind: "adjustment", Kind: "income"}
	if net.IsNegative() {
		row.Kind = "expense"
	}
	switch event.Kind {
	case "buy":
		row.Category = "Stock purchase"
	case "sell":
		row.Category = "Stock sale"
	case "dividend":
		row.Category, row.JournalKind = "Dividend", "income"
	case "split":
		row.Category, row.JournalKind = "Split cash", "income"
	case "reverse":
		row.Category = "Stock reversal"
	}
	if r.Kind == "gold" || r.Kind == "silver" {
		label := "Gold"
		if r.Kind == "silver" {
			label = "Silver"
		}
		row.Category = label + row.Category[len("Stock"):]
	}
	row.Name = r.Name + " · " + row.Category
	return row
}

func saveEquity(ctx context.Context, tx *sql.Tx, r finance.Record, event finance.EquityEvent, keyHash, fingerprint string) error {
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	records := []finance.Record{r}
	var cashID string
	if event.Cash != "0" {
		row := equityCash(r, event)
		cashID = row.ID
		records = append(records, row)
	}
	if _, err = tx.ExecContext(ctx, `SELECT set_config('lifeos.equity',$1,true)`, r.ID); err != nil {
		return err
	}
	// The entries version trigger timestamps all legs in a single statement.
	// Copy that precise instant onto the immutable event for as-of queries.
	if err = persist(ctx, tx, nil, records); err != nil {
		return err
	}
	var seq int64
	return tx.QueryRowContext(ctx, `INSERT INTO finance_equity_event
		(id,position_id,account_id,cash_entry,owner,day,recorded_at,body,position_body,key_hash,fingerprint)
		SELECT $1,entry,$3,nullif($4,''),$5,$6,recorded_at,$7,body,$8,$9
		FROM finance_entry_versions WHERE entry=$2 ORDER BY seq DESC LIMIT 1 RETURNING seq`,
		event.ID, r.ID, r.AccountID, cashID, r.Owner, event.Date, raw, keyHash, fingerprint).Scan(&seq)
}
