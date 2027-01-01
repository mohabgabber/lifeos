package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/internal/finance"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type invitation struct {
	Role           string    `json:"role"`
	FinanceEnabled bool      `json:"financeEnabled"`
	Delivery       string    `json:"delivery"`
	ID             string    `json:"id"`
	Email          string    `json:"email"`
	Expires        time.Time `json:"expires"`
}
type state struct {
	finance.View
	DigitalAssets    map[string]string                 `json:"digitalAssets,omitempty"`
	KrakenDaily      bool                              `json:"krakenDaily"`
	EGXConfigured    bool                              `json:"egxConfigured"`
	Me               member                            `json:"me"`
	Household        string                            `json:"household"`
	Currency         string                            `json:"currency"`
	Members          []member                          `json:"members"`
	Invites          []invitation                      `json:"invites"`
	Documents        []document                        `json:"documents"`
	Rates            map[string]string                 `json:"rates"`
	RatesAt          string                            `json:"ratesAt"`
	Manual           map[string]string                 `json:"manual"`
	BudgetMonth      string                            `json:"budgetMonth"`
	BudgetProgress   map[string]finance.BudgetProgress `json:"budgetProgress"`
	HistoricalValues map[string]string                 `json:"historicalValues"`
	Reminders        []finance.Reminder                `json:"reminders"`
	FinanceLock      lockStatus                        `json:"financeLock"`
	Sync             *financeSync                      `json:"sync,omitempty"`
}

func fetchRecords(ctx context.Context, tx *sql.Tx) ([]finance.Record, error) {
	rows, err := tx.QueryContext(ctx, "SELECT body FROM entries ORDER BY created,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []finance.Record{}
	for rows.Next() {
		var raw []byte
		var record finance.Record
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &record); err != nil {
			return nil, err
		}
		items = append(items, record)
	}
	return items, rows.Err()
}

// The household row serializes writers. Only changed records need to be sent
// back to PostgreSQL, including any sharing changes on dependent entries.
func persist(ctx context.Context, tx *sql.Tx, before, after []finance.Record) error {
	prior := make(map[string]finance.Record, len(before))
	for _, item := range before {
		prior[item.ID] = item
	}
	changed := []finance.Record{}
	for _, item := range after {
		if previous, exists := prior[item.ID]; !exists || !reflect.DeepEqual(previous, item) {
			changed = append(changed, item)
		}
		delete(prior, item.ID)
	}
	for id := range prior {
		if _, err := tx.ExecContext(ctx, "DELETE FROM entries WHERE id=$1", id); err != nil {
			return err
		}
	}
	if len(changed) == 0 {
		return nil
	}
	body, err := json.Marshal(changed)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO entries(id,owner,body)
 SELECT r->>'id',r->>'owner',r FROM jsonb_array_elements($1::jsonb) r
 ON CONFLICT(id) DO UPDATE SET body=excluded.body`, body)
	return err
}

func loadState(ctx context.Context, tx *sql.Tx, r *http.Request, write bool) (state, error) {
	st := state{Members: []member{}, Documents: []document{}, Invites: []invitation{}}
	var rates, manual []byte
	var last sql.NullTime
	query := "SELECT name,currency,quotes,overrides,quoted_at FROM household"
	if write {
		query += " FOR UPDATE"
	} else {
		query += " FOR SHARE"
	}
	if err := tx.QueryRowContext(ctx, query).Scan(&st.Household, &st.Currency, &rates, &manual, &last); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return st, unauthenticated
		}
		return st, err
	}
	var err error
	st.Me, err = who(ctx, tx, r)
	if err != nil {
		return st, err
	}
	if err = json.Unmarshal(rates, &st.Rates); err != nil {
		return st, err
	}
	if err = json.Unmarshal(manual, &st.Manual); err != nil {
		return st, err
	}
	for code, value := range st.Manual {
		st.Rates[code] = value
	}
	st.Rates[st.Currency] = "1"
	if last.Valid {
		st.RatesAt = last.Time.UTC().Format(time.RFC3339)
	}
	err = st.loadMembers(ctx, tx)
	return st, err
}

func (st *state) loadMembers(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT m.id,m.name,m.email,m.role,NOT m.active,coalesce(a.restricted,false) FROM members m LEFT JOIN lifeos_access a ON a.member=m.id WHERE m.active OR $1 ORDER BY m.role DESC,m.name", st.Me.Role == "owner")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m member
		if err = rows.Scan(&m.ID, &m.Name, &m.Email, &m.Role, &m.Disabled, &m.Restricted); err != nil {
			return err
		}
		if st.Me.Role != "owner" && m.ID != st.Me.ID {
			m.Email = ""
			m.Restricted = false
		}
		st.Members = append(st.Members, m)
	}
	return rows.Err()
}

func (st *state) loadInvites(ctx context.Context, tx *sql.Tx) error {
	if st.Me.Role == "owner" {
		rows, err := tx.QueryContext(ctx, `SELECT l.id,l.email,l.expires,CASE WHEN i.restricted THEN 'restricted' ELSE 'member' END,
		 coalesce(i.finance_enabled,true),coalesce(i.delivery,'unknown') FROM links l LEFT JOIN lifeos_invite i ON i.link=l.id
		 WHERE l.kind='invite' AND l.expires>now() ORDER BY l.expires`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item invitation
			if err = rows.Scan(&item.ID, &item.Email, &item.Expires, &item.Role, &item.FinanceEnabled, &item.Delivery); err != nil {
				return err
			}
			st.Invites = append(st.Invites, item)
		}
		if err = rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (st *state) loadExtras(ctx context.Context, tx *sql.Tx, shared bool) error {
	if err := st.loadInvites(ctx, tx); err != nil {
		return err
	}
	ids := []string{}
	for _, rec := range st.Records {
		if rec.DocumentID != "" {
			ids = append(ids, rec.DocumentID)
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,name,owner,octet_length(data),created,sha256,revision,review FROM uploads
 WHERE (owner=$1 AND NOT $2) OR id=ANY($3) ORDER BY created DESC`, st.Me.ID, shared, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var d document
		if err = rows.Scan(&d.ID, &d.Name, &d.Owner, &d.Size, &d.Created, &d.SHA256, &d.Revision, &d.Review); err != nil {
			return err
		}
		st.Documents = append(st.Documents, d)
	}
	return rows.Err()
}
func (s *server) financeRequest(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	if r.Method == "POST" && r.URL.Path == "/api/documents" {
		return s.upload(r)
	}
	write := r.Method != "GET" && r.Method != "HEAD"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st, err := loadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	if r.URL.Path == "/api/rates" {
		if st.Me.Role != "owner" {
			return nil, forbidden
		}
		var q struct{ Currency, Rate string }
		if err = decode(r, &q); err != nil {
			return nil, err
		}
		if !finance.ValidCurrency(q.Currency) || q.Currency == st.Currency {
			return nil, bad("Choose a foreign currency")
		}
		if q.Rate == "" {
			delete(st.Manual, q.Currency)
		} else {
			if e := finance.ParseRate(q.Rate); e != nil {
				return nil, bad(e.Error())
			}
			st.Manual[q.Currency] = q.Rate
		}
		encoded, _ := json.Marshal(st.Manual)
		if _, err = tx.ExecContext(ctx, "UPDATE household SET overrides=$1", encoded); err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	records, err := fetchRecords(ctx, tx)
	if err != nil {
		return nil, err
	}
	scope := r.URL.Query().Get("scope")
	if !write {
		if scope != "" && scope != "mine" && scope != "household" {
			return nil, bad("Choose a valid account scope")
		}
		st.DigitalAssets = digitalAssets
		st.KrakenDaily = os.Getenv("LIFEOS_KRAKEN_DAILY") == "1"
		st.EGXConfigured = os.Getenv("EGX_API_KEY") != ""
		now := time.Now()
		mappings, err := equityIdentities(ctx, tx, records, now, now)
		if err != nil {
			return nil, err
		}
		prices, err := currentPrices(ctx, tx, records, mappings, st.EGXConfigured, now)
		if err != nil {
			return nil, err
		}
		overrides, err := holdingPrices(ctx, tx, records, now, now)
		if err != nil {
			return nil, err
		}
		st.View = finance.SnapshotAtPrices(records, st.Me.ID, scope, st.Currency, st.Rates, prices, overrides, identityQuotes(mappings, prices))
		if r.URL.Path == "/api/state" || r.URL.Path == "/api/export" || r.URL.Path == "/api/v1/finance/budgets" {
			if err = st.accountDetails(ctx, tx); err != nil {
				return nil, err
			}
		}
		if r.URL.Path == "/api/state" || r.URL.Path == "/api/v1/finance/budgets" || r.URL.Path == "/api/export" {
			st.BudgetMonth = time.Now().In(s.zone).Format("2006-01")
			if r.URL.Path == "/api/v1/finance/budgets" && r.URL.Query().Has("month") {
				st.BudgetMonth = r.URL.Query().Get("month")
			}
			if !finance.ValidMonth(st.BudgetMonth) {
				return nil, bad("Choose a budget month as YYYY-MM")
			}
			if err = st.loadSpending(ctx, tx, s.zone); err != nil {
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
			return nil, writeCSV(w, r, st.View)
		case "/api/v1/finance/budgets":
			return map[string]any{"month": st.BudgetMonth, "budgetProgress": st.BudgetProgress}, tx.Commit()
		case "/api/state":
			st.FinanceLock, err = financeLock(ctx, tx, st.Me.ID, sessionDigest(r))
			if err != nil {
				return nil, err
			}
			if st.FinanceLock.Locked {
				return nil, financeLocked
			}
			st.Reminders = finance.Reminders(st.Records, st.Me.ID, scope, now.In(s.zone))
			if err = st.loadExtras(ctx, tx, scope == "household"); err != nil {
				return nil, err
			}
			result, err := st.syncState(ctx, tx, r)
			if err != nil {
				return nil, err
			}
			return result, tx.Commit()
		default:
			return nil, download(w, r, tx, st)
		}
	}
	id := r.PathValue("id")
	if strings.HasPrefix(id, "journal_") && (r.Pattern == "PUT /api/records/{id}" || r.Pattern == "DELETE /api/records/{id}") {
		return nil, problem{409, "Posted entries must be reversed in the journal"}
	}
	if strings.HasPrefix(id, "equity_") && (r.Pattern == "PUT /api/records/{id}" || r.Pattern == "DELETE /api/records/{id}") {
		return nil, problem{409, "Manage this entry through its stock position"}
	}
	if strings.HasPrefix(id, "funded_") && (r.Pattern == "PUT /api/records/{id}" || r.Pattern == "DELETE /api/records/{id}") {
		return nil, problem{409, "Manage this payment through its funded certificate"}
	}
	if r.Pattern == "DELETE /api/documents/{id}" {
		if r.URL.Query().Has("revision") {
			revision, e := strconv.Atoi(r.URL.Query().Get("revision"))
			if e != nil || revision <= 0 {
				return nil, bad("Choose a valid document revision")
			}
			var current int
			if err = tx.QueryRowContext(ctx, "SELECT revision FROM uploads WHERE id=$1 AND owner=$2 FOR UPDATE", id, st.Me.ID).Scan(&current); err != nil {
				return nil, err
			}
			if current != revision {
				return nil, problem{409, "The document changed. Reload before removing it."}
			}
		}
		var protected bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM finance_journal WHERE owner=$1 AND body->>'documentId'=$2)
		  OR EXISTS(SELECT FROM entries WHERE owner=$1 AND body->>'subtype' IN ('funded','brokerage') AND body->>'documentId'=$2)`, st.Me.ID, id).Scan(&protected); err != nil {
			return nil, err
		}
		if protected {
			return nil, problem{409, "Keep the original document with its posted transaction"}
		}
		for _, item := range records {
			if item.DocumentID == id && item.Owner == st.Me.ID {
				return nil, bad("Unlink this document before removing it")
			}
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM uploads WHERE id=$1 AND owner=$2", id, st.Me.ID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, missing
		}
		return done, tx.Commit()
	}
	members := map[string]bool{}
	for _, m := range st.Members {
		members[m.ID] = !m.Disabled
	}
	before := slices.Clone(records)
	now := time.Now().In(s.zone)
	records, _ = finance.PostDue(records, now)
	var result any
	var wake bool
	if r.URL.Path == "/api/import" {
		records, result, err = importCSV(r, records, st.Me.ID, st.Currency, members)
		if err != nil {
			return nil, err
		}
	} else if r.Pattern == "PUT /api/v1/finance/accounts/{id}/archive" {
		var change finance.ArchiveChange
		if err = decode(r, &change); err != nil {
			return nil, err
		}
		if err = finance.ArchiveAccount(records, st.Me.ID, id, change, now); err != nil {
			return nil, mutationError(err)
		}
		result = done
	} else if r.Pattern == "PUT /api/v1/finance/schedules/{id}/next" {
		var change finance.ScheduleChange
		if err = decode(r, &change); err != nil {
			return nil, err
		}
		if err = finance.ChangeNext(records, st.Me.ID, id, change, now); err != nil {
			return nil, mutationError(err)
		}
		records, _ = finance.PostDue(records, now)
		result = done
	} else {
		var input finance.Record
		old := existingAccount(records, st.Me.ID, id)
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
			if err = decode(r, &input); err != nil {
				return nil, err
			}
			if input.Kind == "account" && input.Date > now.Format(time.DateOnly) {
				return nil, bad("The account opening date cannot be in the future")
			}
			if (input.Kind == "gold" || input.Kind == "silver") && (input.Date > now.Format(time.DateOnly) || input.QuoteDate > now.Format(time.DateOnly)) {
				return nil, bad("Choose a purchase date and price date through today")
			}
		}
		if input.DocumentID != "" {
			var owned bool
			if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM uploads WHERE id=$1 AND owner=$2)", input.DocumentID, st.Me.ID).Scan(&owned); err != nil {
				return nil, err
			}
			if !owned {
				return nil, missing
			}
		}
		if r.Method == "POST" {
			id = randomID()
			if key := r.Header.Get("Idempotency-Key"); key != "" {
				raw, _ := json.Marshal(input)
				fingerprint := digest(string(raw))
				var old, oldID string
				err = tx.QueryRowContext(ctx, "SELECT fingerprint,record FROM request_keys WHERE member=$1 AND key=$2", st.Me.ID, digest(key)).Scan(&old, &oldID)
				if err == nil {
					if old != fingerprint {
						return nil, problem{409, "Request key already used"}
					}
					return map[string]any{"ok": true, "id": oldID}, nil
				}
				if !errors.Is(err, sql.ErrNoRows) {
					return nil, err
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO request_keys(member,key,fingerprint,record) VALUES($1,$2,$3,$4)", st.Me.ID, digest(key), fingerprint, id); err != nil {
					return nil, err
				}
			}
		}
		wake = input.Market != "" && input.Market != "CRYPTO"
		records, err = finance.Mutate(records, st.Me.ID, st.Currency, r.Method, id, input, members)
		if err != nil {
			return nil, mutationError(err)
		}
		if input.DocumentID != "" && input.Kind == "expense" {
			current := ""
			if r.Method == "PUT" {
				current = id
			}
			for _, row := range records {
				if row.ID == id && row.Owner == st.Me.ID {
					if err = guardReviewedReceipt(ctx, tx, st.Me.ID, current, row.DocumentID, row.AccountID, row.Currency, row.Date, row.Amount, nil); err != nil {
						return nil, err
					}
					break
				}
			}
		}
		if old.ID != "" {
			if err = preserveAccount(ctx, tx, old, records, r.Method); err != nil {
				return nil, err
			}
		}
		records, _ = finance.PostDue(records, now)
		result = map[string]any{"ok": true, "id": id}
	}
	if err = finance.ValidateCredit(records, st.Me.ID); err != nil {
		return nil, problem{409, err.Error()}
	}
	if err = persist(ctx, tx, before, records); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if wake {
		select {
		case s.stockWake <- struct{}{}:
		default:
		}
	}
	return result, nil
}

func mutationError(err error) error {
	if errors.Is(err, finance.ErrNotFound) {
		return missing
	}
	if errors.Is(err, finance.ErrConflict) {
		return problem{409, err.Error()}
	}
	return bad(err.Error())
}
