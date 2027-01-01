package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
)

func LoadEquity(ctx context.Context, tx *sql.Tx, id, actor, scope string, ownerOnly bool) (finance.EquityBook, finance.Record, error) {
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
		return book, account, platform.Missing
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
		return book, account, platform.Missing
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

func SaveEquity(ctx context.Context, tx *sql.Tx, r finance.Record, event finance.EquityEvent, keyHash, fingerprint string) error {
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
	if err = Persist(ctx, tx, nil, records); err != nil {
		return err
	}
	var seq int64
	return tx.QueryRowContext(ctx, `INSERT INTO finance_equity_event
		(id,position_id,account_id,cash_entry,owner,day,recorded_at,body,position_body,key_hash,fingerprint)
		SELECT $1,entry,$3,nullif($4,''),$5,$6,recorded_at,$7,body,$8,$9
		FROM finance_entry_versions WHERE entry=$2 ORDER BY seq DESC LIMIT 1 RETURNING seq`,
		event.ID, r.ID, r.AccountID, cashID, r.Owner, event.Date, raw, keyHash, fingerprint).Scan(&seq)
}
