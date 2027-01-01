package markets

import (
	"database/sql"
	"errors"
	financemodel "lifeos/backend/finance/model"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	systemmodel "lifeos/backend/system/model"
	"net/http"
	"strings"
	"time"
)

func MarketRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	for _, path := range []string{"GET /outlook", "POST /scenarios", "GET /instruments", "GET /instruments/{id}/quote", "GET /instruments/{id}/coverage", "GET /instruments/{id}/history", "POST /instruments/{id}/import", "GET /watchlists", "PUT /watchlists/{id}", "DELETE /watchlists/{id}", "GET /valuation"} {
		method, resource, _ := strings.Cut(path, " /")
		register(method+" "+marketsmodel.FinanceRoot+resource, platform.BindEndpoint(s, MarketRequest))
	}
}

func MarketRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var base string
	if err = tx.QueryRowContext(ctx, "SELECT currency FROM household FOR SHARE").Scan(&base); errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Unauthenticated
	} else if err != nil {
		return nil, err
	}
	me, err := platform.Who(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	path := strings.TrimPrefix(r.URL.Path, marketsmodel.FinanceRoot)
	if path == "outlook" {
		if scope := r.URL.Query().Get("scope"); scope != "" && scope != "mine" {
			return nil, platform.Forbidden
		}
		st, e := financeservice.LoadState(ctx, tx, r, false)
		if e != nil {
			return nil, e
		}
		records, e := financemodel.FetchRecords(ctx, tx)
		if e != nil {
			return nil, e
		}
		_, loc := systemmodel.MemberLocalTime(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: me, Session: platform.SessionDigest(r)}})
		return financemodel.FinanceOutlook(records, me.ID, base, st.Rates, time.Now().In(loc)), nil
	}
	if path == "scenarios" {
		return financemodel.FinanceScenarios(r, base)
	}
	if path == "valuation" {
		return financeservice.Valuation(s, tx, r, me.ID, base)
	}
	if path == "performance" {
		return systemmodel.Performance(s, tx, r, me.ID, base)
	}
	viewer := me.ID
	if r.URL.Query().Get("scope") == "household" {
		viewer = ""
		if strings.HasPrefix(path, "watchlists/") {
			return nil, platform.Forbidden
		}
	}
	if path == "instruments" || path == "watchlists" {
		return marketsmodel.Discover(tx, r, viewer, base, path == "watchlists")
	}
	l, ok := marketsmodel.Identify(r.PathValue("id"), base)
	if !ok {
		return nil, platform.Missing
	}
	if strings.HasPrefix(path, "watchlists/") {
		symbol := strings.TrimPrefix(l.ID, l.Venue+"-")
		if r.Method == "PUT" {
			if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,7199))", me.ID); err != nil {
				return nil, err
			}
			var full bool
			if err = tx.QueryRowContext(ctx, `SELECT count(*)>=100 AND NOT coalesce(bool_or(venue=$2 AND ticker=$3),false) FROM finance_watch WHERE member=$1`, me.ID, l.Venue, symbol).Scan(&full); err != nil {
				return nil, err
			}
			if full {
				return nil, platform.Bad("Remove a watchlist item before adding another (100 maximum)")
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO finance_watch(member,venue,ticker) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", me.ID, l.Venue, symbol)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM finance_watch WHERE member=$1 AND venue=$2 AND ticker=$3", me.ID, l.Venue, symbol)
		}
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		if r.Method == "PUT" {
			select {
			case s.StockWake <- struct{}{}:
			default:
			}
		}
		return platform.Done, nil
	}
	if strings.HasSuffix(path, "/import") {
		if me.Role != "owner" {
			return nil, platform.Forbidden
		}
		return marketsmodel.ImportMarket(tx, r, l, me.ID)
	}
	listings := []marketsmodel.Listing{l}
	if err = marketsmodel.LatestQuotes(ctx, tx, viewer, listings); err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, "/quote") {
		return listings[0], nil
	}
	return marketsmodel.MarketHistory(tx, r, listings[0], base, strings.HasSuffix(path, "/coverage"))
}
