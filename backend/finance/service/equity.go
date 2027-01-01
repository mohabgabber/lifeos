package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/shopspring/decimal"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"net/http"
	"strings"
	"time"
)

func EquityRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	const route = marketsmodel.FinanceRoot + "positions"
	register("POST "+route, platform.BindEndpoint(s, equityRequest))
	register("GET "+route+"/{id}", platform.BindEndpoint(s, equityRequest))
	register("POST "+route+"/{id}/events", platform.BindEndpoint(s, equityRequest))
}

func equityRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	write := r.Method == http.MethodPost
	st, err := LoadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	owner, id, scope := st.Me.ID, r.PathValue("id"), r.URL.Query().Get("scope")
	if scope != "" && scope != "mine" && scope != "household" {
		return nil, platform.Bad("Choose a valid scope")
	}
	if !write {
		book, _, err := financemodel.LoadEquity(ctx, tx, id, owner, scope, false)
		if err != nil {
			return nil, err
		}
		return book, tx.Commit()
	}

	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, platform.Bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var opening finance.EquityOpening
	var order finance.EquityOrder
	var input any = &order
	if id == "" {
		input = &opening
	}
	if err = platform.Decode(r, input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	fingerprint := platform.Digest(r.Pattern + "\x00" + id + "\x00" + string(raw))
	var previous, priorID string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint,position_id FROM finance_equity_event
		WHERE owner=$1 AND key_hash=$2`, owner, platform.Digest(key)).Scan(&previous, &priorID)
	if err == nil {
		if previous != fingerprint {
			return nil, platform.Problem{Code: 409, Text: "Request key already used for a different position event"}
		}
		// A disconnected client can retry after a sale, account closure, or
		// newer event. The existing order must not move money a second time.
		book, _, e := financemodel.LoadEquity(ctx, tx, priorID, owner, "", true)
		if e != nil {
			return nil, e
		}
		return book, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	today := time.Now().In(s.Zone).Format(time.DateOnly)
	eventID := "equity_" + platform.RandomID()
	var book finance.EquityBook
	var account finance.Record
	if id == "" {
		accounts, e := financemodel.JournalAccounts(ctx, tx, owner, opening.AccountID, "")
		if e != nil {
			return nil, e
		}
		account = accounts[0]
		members := map[string]bool{}
		for _, m := range st.Members {
			members[m.ID] = !m.Disabled
		}
		book, err = finance.OpenEquity(opening, account, members, owner, "equity_"+platform.RandomID(), eventID, today)
	} else {
		book, account, err = financemodel.LoadEquity(ctx, tx, id, owner, "", true)
		if err != nil {
			return nil, err
		}
		if account.Archived {
			return nil, platform.Problem{Code: 409, Text: "Restore this cash account before recording another event"}
		}
		if err = finance.EquityAccount(book.Position, account); err != nil {
			return nil, financemodel.MutationError(err)
		}
		book, err = book.Post(order, eventID, today)
	}
	if err != nil {
		return nil, financemodel.MutationError(err)
	}
	event := book.Events[len(book.Events)-1]
	if event.Kind == "buy" && id != "" && book.Position.Kind == "stock" {
		// The ticker recorded at purchase can now belong to a different
		// issuer. Never add a new issuer's shares to the retired FIFO lots.
		resolved, e := marketsmodel.ResolveEquityListings(ctx, tx, []finance.Record{book.Position}, event.Date, marketsmodel.ListingLatest)
		if e != nil {
			return nil, e
		}
		if resolved[id].Status == "delisted" {
			return nil, platform.Problem{Code: 409, Text: "This security was delisted. Use a new position for a different issuer"}
		}
	}
	cash := decimal.RequireFromString(event.Cash)
	if cash.IsNegative() {
		legs := []financemodel.JournalLeg{{Bucket: "account", AccountID: account.ID, Currency: account.Currency, Amount: cash}}
		if err = financemodel.CheckJournalDebits(ctx, tx, []finance.Record{account}, legs, false, event.Date, today); err != nil {
			return nil, err
		}
	}
	if err = financemodel.SaveEquity(ctx, tx, book.Position, event, platform.Digest(key), fingerprint); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if event.Kind == "buy" || event.Kind == "reverse" {
		select {
		case s.StockWake <- struct{}{}:
		default:
		}
	}
	return book, nil
}
