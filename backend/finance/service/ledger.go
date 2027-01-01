package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"time"
)

type State struct {
	finance.View
	DigitalAssets    map[string]string                 `json:"digitalAssets,omitempty"`
	KrakenDaily      bool                              `json:"krakenDaily"`
	EGXConfigured    bool                              `json:"egxConfigured"`
	Me               platform.Member                   `json:"me"`
	Household        string                            `json:"household"`
	Currency         string                            `json:"currency"`
	Members          []platform.Member                 `json:"members"`
	Invites          []financemodel.Invitation         `json:"invites"`
	Documents        []financemodel.Document           `json:"documents"`
	Rates            map[string]string                 `json:"rates"`
	RatesAt          string                            `json:"ratesAt"`
	Manual           map[string]string                 `json:"manual"`
	BudgetMonth      string                            `json:"budgetMonth"`
	BudgetProgress   map[string]finance.BudgetProgress `json:"budgetProgress"`
	HistoricalValues map[string]string                 `json:"historicalValues"`
	Reminders        []finance.Reminder                `json:"reminders"`
	FinanceLock      platform.LockStatus               `json:"financeLock"`
	Sync             *syncdatamodel.FinanceSync        `json:"sync,omitempty"`
}

func LoadState(ctx context.Context, tx *sql.Tx, r *http.Request, write bool) (State, error) {
	st := State{Members: []platform.Member{}, Documents: []financemodel.Document{}, Invites: []financemodel.Invitation{}}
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
			return st, platform.Unauthenticated
		}
		return st, err
	}
	var err error
	st.Me, err = platform.Who(ctx, tx, r)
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
	err = st.LoadMembers(ctx, tx)
	return st, err
}

func (st *State) LoadMembers(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT m.id,m.name,m.email,m.role,NOT m.active,coalesce(a.restricted,false) FROM members m LEFT JOIN lifeos_access a ON a.member=m.id WHERE m.active OR $1 ORDER BY m.role DESC,m.name", st.Me.Role == "owner")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m platform.Member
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

func (st *State) LoadInvites(ctx context.Context, tx *sql.Tx) error {
	if st.Me.Role == "owner" {
		rows, err := tx.QueryContext(ctx, `SELECT l.id,l.email,l.expires,CASE WHEN i.restricted THEN 'restricted' ELSE 'member' END,
		 coalesce(i.finance_enabled,true),coalesce(i.delivery,'unknown') FROM links l LEFT JOIN lifeos_invite i ON i.link=l.id
		 WHERE l.kind='invite' AND l.expires>now() ORDER BY l.expires`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item financemodel.Invitation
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

func (st *State) LoadExtras(ctx context.Context, tx *sql.Tx, shared bool) error {
	if err := st.LoadInvites(ctx, tx); err != nil {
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
		var d financemodel.Document
		if err = rows.Scan(&d.ID, &d.Name, &d.Owner, &d.Size, &d.Created, &d.SHA256, &d.Revision, &d.Review); err != nil {
			return err
		}
		st.Documents = append(st.Documents, d)
	}
	return rows.Err()
}
