package finance

import (
	"database/sql"
	"encoding/json"
	"errors"
	financemodel "lifeos/backend/finance/model"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	systemmodel "lifeos/backend/system/model"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

func FinanceRequest(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	if r.Method == "POST" && r.URL.Path == "/api/documents" {
		return upload(s, r)
	}
	write := r.Method != "GET" && r.Method != "HEAD"
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st, err := financeservice.LoadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	if r.URL.Path == "/api/rates" {
		if st.Me.Role != "owner" {
			return nil, platform.Forbidden
		}
		var q struct{ Currency, Rate string }
		if err = platform.Decode(r, &q); err != nil {
			return nil, err
		}
		if !finance.ValidCurrency(q.Currency) || q.Currency == st.Currency {
			return nil, platform.Bad("Choose a foreign currency")
		}
		if q.Rate == "" {
			delete(st.Manual, q.Currency)
		} else {
			if e := finance.ParseRate(q.Rate); e != nil {
				return nil, platform.Bad(e.Error())
			}
			st.Manual[q.Currency] = q.Rate
		}
		encoded, _ := json.Marshal(st.Manual)
		if _, err = tx.ExecContext(ctx, "UPDATE household SET overrides=$1", encoded); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	records, err := financemodel.FetchRecords(ctx, tx)
	if err != nil {
		return nil, err
	}
	scope := r.URL.Query().Get("scope")
	if !write {
		if scope != "" && scope != "mine" && scope != "household" {
			return nil, platform.Bad("Choose a valid account scope")
		}
		st.DigitalAssets = marketsmodel.DigitalAssets
		st.KrakenDaily = os.Getenv("LIFEOS_KRAKEN_DAILY") == "1"
		st.EGXConfigured = os.Getenv("EGX_API_KEY") != ""
		now := time.Now()
		mappings, err := financemodel.EquityIdentities(ctx, tx, records, now, now)
		if err != nil {
			return nil, err
		}
		prices, err := financemodel.CurrentPrices(ctx, tx, records, mappings, st.EGXConfigured, now)
		if err != nil {
			return nil, err
		}
		overrides, err := financemodel.HoldingPrices(ctx, tx, records, now, now)
		if err != nil {
			return nil, err
		}
		st.View = finance.SnapshotAtPrices(records, st.Me.ID, scope, st.Currency, st.Rates, prices, overrides, financemodel.IdentityQuotes(mappings, prices))
		if r.URL.Path == "/api/state" || r.URL.Path == "/api/export" || r.URL.Path == "/api/v1/finance/budgets" {
			if err = st.AccountDetails(ctx, tx); err != nil {
				return nil, err
			}
		}
		if r.URL.Path == "/api/state" || r.URL.Path == "/api/v1/finance/budgets" || r.URL.Path == "/api/export" {
			st.BudgetMonth = time.Now().In(s.Zone).Format("2006-01")
			if r.URL.Path == "/api/v1/finance/budgets" && r.URL.Query().Has("month") {
				st.BudgetMonth = r.URL.Query().Get("month")
			}
			if !finance.ValidMonth(st.BudgetMonth) {
				return nil, platform.Bad("Choose a budget month as YYYY-MM")
			}
			if err = st.LoadSpending(ctx, tx, s.Zone); err != nil {
				return nil, err
			}
		}
		if st.Records == nil {
			st.Records = []finance.Record{}
		}
		switch r.URL.Path {
		case "/api/export":
			if err = tx.Commit(); err != nil {
				return nil, err
			}
			st.View.Values = st.HistoricalValues
			return nil, financemodel.WriteCSV(w, r, st.View)
		case "/api/v1/finance/budgets":
			return map[string]any{"month": st.BudgetMonth, "budgetProgress": st.BudgetProgress}, tx.Commit()
		case "/api/state":
			st.FinanceLock, err = platform.FinanceLock(ctx, tx, st.Me.ID, platform.SessionDigest(r))
			if err != nil {
				return nil, err
			}
			if st.FinanceLock.Locked {
				return nil, platform.FinanceLocked
			}
			st.Reminders = finance.Reminders(st.Records, st.Me.ID, scope, now.In(s.Zone))
			if err = st.LoadExtras(ctx, tx, scope == "household"); err != nil {
				return nil, err
			}
			result, err := st.SyncState(ctx, tx, r)
			if err != nil {
				return nil, err
			}
			return result, tx.Commit()
		default:
			return nil, financeservice.Download(w, r, tx, st)
		}
	}
	id := r.PathValue("id")
	if strings.HasPrefix(id, "journal_") && (r.Pattern == "PUT /api/records/{id}" || r.Pattern == "DELETE /api/records/{id}") {
		return nil, platform.Problem{Code: 409, Text: "Posted entries must be reversed in the journal"}
	}
	if strings.HasPrefix(id, "equity_") && (r.Pattern == "PUT /api/records/{id}" || r.Pattern == "DELETE /api/records/{id}") {
		return nil, platform.Problem{Code: 409, Text: "Manage this entry through its stock position"}
	}
	if strings.HasPrefix(id, "funded_") && (r.Pattern == "PUT /api/records/{id}" || r.Pattern == "DELETE /api/records/{id}") {
		return nil, platform.Problem{Code: 409, Text: "Manage this payment through its funded certificate"}
	}
	if r.Pattern == "DELETE /api/documents/{id}" {
		if r.URL.Query().Has("revision") {
			revision, e := strconv.Atoi(r.URL.Query().Get("revision"))
			if e != nil || revision <= 0 {
				return nil, platform.Bad("Choose a valid document revision")
			}
			var current int
			if err = tx.QueryRowContext(ctx, "SELECT revision FROM uploads WHERE id=$1 AND owner=$2 FOR UPDATE", id, st.Me.ID).Scan(&current); err != nil {
				return nil, err
			}
			if current != revision {
				return nil, platform.Problem{Code: 409, Text: "The document changed. Reload before removing it."}
			}
		}
		var protected bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM finance_journal WHERE owner=$1 AND body->>'documentId'=$2)
		  OR EXISTS(SELECT FROM entries WHERE owner=$1 AND body->>'subtype' IN ('funded','brokerage') AND body->>'documentId'=$2)`, st.Me.ID, id).Scan(&protected); err != nil {
			return nil, err
		}
		if protected {
			return nil, platform.Problem{Code: 409, Text: "Keep the original document with its posted transaction"}
		}
		for _, item := range records {
			if item.DocumentID == id && item.Owner == st.Me.ID {
				return nil, platform.Bad("Unlink this document before removing it")
			}
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM uploads WHERE id=$1 AND owner=$2", id, st.Me.ID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, platform.Missing
		}
		return platform.Done, tx.Commit()
	}
	members := map[string]bool{}
	for _, m := range st.Members {
		members[m.ID] = !m.Disabled
	}
	before := slices.Clone(records)
	now := time.Now().In(s.Zone)
	records, _ = finance.PostDue(records, now)
	var result any
	var wake bool
	if r.URL.Path == "/api/import" {
		records, result, err = financemodel.ImportCSV(r, records, st.Me.ID, st.Currency, members)
		if err != nil {
			return nil, err
		}
	} else if r.Pattern == "PUT /api/v1/finance/accounts/{id}/archive" {
		var change finance.ArchiveChange
		if err = platform.Decode(r, &change); err != nil {
			return nil, err
		}
		if err = finance.ArchiveAccount(records, st.Me.ID, id, change, now); err != nil {
			return nil, financemodel.MutationError(err)
		}
		result = platform.Done
	} else if r.Pattern == "PUT /api/v1/finance/schedules/{id}/next" {
		var change finance.ScheduleChange
		if err = platform.Decode(r, &change); err != nil {
			return nil, err
		}
		if err = finance.ChangeNext(records, st.Me.ID, id, change, now); err != nil {
			return nil, financemodel.MutationError(err)
		}
		records, _ = finance.PostDue(records, now)
		result = platform.Done
	} else {
		var input finance.Record
		old := systemmodel.ExistingAccount(records, st.Me.ID, id)
		if old.ID != "" && r.Method == "PUT" {
			// Older clients don't know about this metadata. Only explicit
			// empty strings or zero should clear it.
			input.Provider, input.Date = old.Provider, old.Date
			input.DisplayOrder, input.CreditLimit = old.DisplayOrder, old.CreditLimit
		} else if r.Method == "PUT" {
			for _, previous := range records {
				if previous.ID == id && previous.Owner == st.Me.ID {
					input.Tags, input.Subcategory = slices.Clone(previous.Tags), previous.Subcategory
					input.Rollover, input.StartMonth, input.Threshold = previous.Rollover, previous.StartMonth, previous.Threshold
					input.Weight, input.WeightUnit = previous.Weight, previous.WeightUnit
					input.MetalBasis, input.MetalPriceType = previous.MetalBasis, previous.MetalPriceType
					input.QuoteDate, input.ReferencePrice, input.SpotPrice = previous.QuoteDate, previous.ReferencePrice, previous.SpotPrice
					input.AcquisitionFees, input.Workmanship, input.ResaleDeduction = previous.AcquisitionFees, previous.Workmanship, previous.ResaleDeduction
					input.Provider = previous.Provider
					input.ReminderDays, input.ReminderEnabled, input.TimeZone = previous.ReminderDays, previous.ReminderEnabled, previous.TimeZone
					break
				}
			}
		}
		if r.Method != "DELETE" {
			if err = platform.Decode(r, &input); err != nil {
				return nil, err
			}
			if input.Kind == "account" && input.Date > now.Format(time.DateOnly) {
				return nil, platform.Bad("The account opening date cannot be in the future")
			}
			if (input.Kind == "gold" || input.Kind == "silver") && (input.Date > now.Format(time.DateOnly) || input.QuoteDate > now.Format(time.DateOnly)) {
				return nil, platform.Bad("Choose a purchase date and price date through today")
			}
		}
		if input.DocumentID != "" {
			var owned bool
			if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM uploads WHERE id=$1 AND owner=$2)", input.DocumentID, st.Me.ID).Scan(&owned); err != nil {
				return nil, err
			}
			if !owned {
				return nil, platform.Missing
			}
		}
		if r.Method == "POST" {
			id = platform.RandomID()
			if key := r.Header.Get("Idempotency-Key"); key != "" {
				raw, _ := json.Marshal(input)
				fingerprint := platform.Digest(string(raw))
				var old, oldID string
				err = tx.QueryRowContext(ctx, "SELECT fingerprint,record FROM request_keys WHERE member=$1 AND key=$2", st.Me.ID, platform.Digest(key)).Scan(&old, &oldID)
				if err == nil {
					if old != fingerprint {
						return nil, platform.Problem{Code: 409, Text: "Request key already used"}
					}
					return map[string]any{"ok": true, "id": oldID}, nil
				}
				if !errors.Is(err, sql.ErrNoRows) {
					return nil, err
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO request_keys(member,key,fingerprint,record) VALUES($1,$2,$3,$4)", st.Me.ID, platform.Digest(key), fingerprint, id); err != nil {
					return nil, err
				}
			}
		}
		wake = input.Market != "" && input.Market != "CRYPTO"
		records, err = finance.Mutate(records, st.Me.ID, st.Currency, r.Method, id, input, members)
		if err != nil {
			return nil, financemodel.MutationError(err)
		}
		if input.DocumentID != "" && input.Kind == "expense" {
			current := ""
			if r.Method == "PUT" {
				current = id
			}
			for _, row := range records {
				if row.ID == id && row.Owner == st.Me.ID {
					if err = financemodel.GuardReviewedReceipt(ctx, tx, st.Me.ID, current, row.DocumentID, row.AccountID, row.Currency, row.Date, row.Amount, nil); err != nil {
						return nil, err
					}
					break
				}
			}
		}
		if old.ID != "" {
			if err = systemmodel.PreserveAccount(ctx, tx, old, records, r.Method); err != nil {
				return nil, err
			}
		}
		records, _ = finance.PostDue(records, now)
		result = map[string]any{"ok": true, "id": id}
	}
	if err = finance.ValidateCredit(records, st.Me.ID); err != nil {
		return nil, platform.Problem{Code: 409, Text: err.Error()}
	}
	if err = financemodel.Persist(ctx, tx, before, records); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if wake {
		select {
		case s.StockWake <- struct{}{}:
		default:
		}
	}
	return result, nil
}
