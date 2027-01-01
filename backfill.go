package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"lifeos/internal/finance"
)

// A server administrator must explicitly authorize both the provider and
// permanent storage for the selected venues. Nothing in an API request can
// change the destination, token, public source name or quota.
type backfillConfig struct {
	endpoint, token, source, provider, reason string
	markets                                   []string
	limit                                     int
}

func configuredBackfill() backfillConfig {
	c := backfillConfig{reason: "Historical backfill is not configured. Existing history and CSV imports remain available."}
	if os.Getenv("LEDGER_BACKFILL_ARCHIVE") != "1" {
		c.reason = "No provider is authorized for permanent history storage."
		return c
	}
	endpoint := strings.TrimSpace(os.Getenv("LEDGER_BACKFILL_URL"))
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || strings.Contains(endpoint, "#") {
		return c
	}
	token := os.Getenv("LEDGER_BACKFILL_TOKEN")
	if len(token) == 0 || len(token) > 4096 || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return c
	}
	source := strings.TrimSpace(os.Getenv("LEDGER_BACKFILL_SOURCE"))
	if source == "" || !finance.ValidLabel(source, 90) || strings.ContainsAny(source[:1], "=+-@") || strings.Contains(source, token) {
		return c
	}
	markets := strings.Split(os.Getenv("LEDGER_BACKFILL_MARKETS"), ",")
	for i, market := range markets {
		markets[i] = strings.ToUpper(strings.TrimSpace(market))
		switch markets[i] {
		case "US", "EGX", "METALS", "FX":
		default:
			return c
		}
	}
	limit, err := strconv.Atoi(env("LEDGER_BACKFILL_DAILY_LIMIT", "24"))
	if err != nil || limit < 1 || limit > 1440 {
		return c
	}
	return backfillConfig{endpoint: endpoint, token: token, source: source, provider: digest(endpoint + "\x00" + source), markets: markets, limit: limit}
}

func (c backfillConfig) blocked(venue string) string {
	if c.reason != "" {
		return c.reason
	}
	if !slices.Contains(c.markets, venue) {
		return "Historical storage is not authorized for this market."
	}
	return ""
}

type backfillRange struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Basis string `json:"basis"`
}

func (b *backfillRange) validate(l listing, now time.Time) error {
	if b.Basis == "" {
		b.Basis = "raw"
	}
	if b.Basis != "raw" && !(b.Basis == "adjusted" && l.Kind == "stock") {
		return bad("Adjusted history is only available for stocks")
	}
	zone, err := time.LoadLocation(l.Zone)
	if err != nil {
		return err
	}
	if !marketDate(b.From) || !marketDate(b.To) || b.From > b.To || b.To > now.In(zone).Format(time.DateOnly) {
		return bad("Choose inclusive session dates through today in this market")
	}
	from, _ := time.Parse(time.DateOnly, b.From)
	to, _ := time.Parse(time.DateOnly, b.To)
	if to.After(from.AddDate(0, 0, 3659)) {
		return bad("Request at most 3,660 days at a time")
	}
	return nil
}

type backfillControl struct {
	Version int    `json:"version"`
	Action  string `json:"action"`
}

type backfillSummary struct {
	backfillRange
	ID          string     `json:"id"`
	Listing     string     `json:"listing"`
	Source      string     `json:"source"`
	State       string     `json:"state"`
	Version     int        `json:"version"`
	Pages       int        `json:"pages"`
	Attempts    int        `json:"attempts"`
	Rows        int        `json:"rows"`
	Added       int        `json:"added"`
	Unchanged   int        `json:"unchanged"`
	Corrections int        `json:"corrections"`
	First       string     `json:"first,omitempty"`
	Last        string     `json:"last,omitempty"`
	Checksum    string     `json:"checksum,omitempty"`
	Issue       string     `json:"issue,omitempty"`
	RetryAt     *time.Time `json:"retryAt,omitempty"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

type backfillStatus struct {
	Enabled    bool              `json:"enabled"`
	CanManage  bool              `json:"canManage"`
	Reason     string            `json:"reason,omitempty"`
	Source     string            `json:"source,omitempty"`
	DailyLimit int               `json:"dailyLimit"`
	Used       int               `json:"used"`
	NextAt     *time.Time        `json:"nextAt,omitempty"`
	Jobs       []backfillSummary `json:"jobs"`
}

func (s *server) backfillRoutes(register func(string, endpoint)) {
	const route = financeRoot + "instruments/{id}/backfills"
	register("GET "+route, s.backfillRequest)
	register("POST "+route, s.backfillRequest)
	register("POST "+route+"/{job}", s.backfillRequest)
}

func (s *server) backfillRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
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
	manage := st.Me.Role == "owner"
	if write && !manage {
		return nil, forbidden
	}
	l, ok := identify(r.PathValue("id"), st.Currency)
	if !ok {
		return nil, missing
	}
	c := configuredBackfill()
	if l.Venue == "FX" && c.blocked("FX") != "" {
		c = blendedHistory()
	}
	if write {
		if err = manageBackfill(tx, r, c, l, st.Me.ID); err != nil {
			return nil, err
		}
	}
	out := backfillStatus{CanManage: manage, Reason: c.blocked(l.Venue), Jobs: []backfillSummary{}}
	out.Enabled = out.Reason == ""
	if out.Enabled {
		out.Source, out.DailyLimit = c.source, c.limit
		if manage {
			out.Used, out.NextAt, err = backfillQuota(ctx, tx, c)
			if err != nil {
				return nil, err
			}
		}
	}
	if manage {
		out.Jobs, err = listBackfills(ctx, tx, st.Me.ID, l.ID)
		if err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

func manageBackfill(tx *sql.Tx, r *http.Request, c backfillConfig, l listing, actor string) error {
	ctx := r.Context()
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return bad("Supply an Idempotency-Key up to 256 bytes")
	}
	job := r.PathValue("job")
	var dates backfillRange
	var control backfillControl
	var input any = &dates
	if job != "" {
		input = &control
	}
	if err := decode(r, input); err != nil {
		return err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	hash := digest(l.ID + "\x00" + job + "\x00" + string(raw))
	var prior string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint FROM finance_backfill_request WHERE actor=$1 AND key_hash=$2`, actor, digest(key)).Scan(&prior)
	if err == nil {
		if prior != hash {
			return problem{409, "Request key already used for another history request"}
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if reason := c.blocked(l.Venue); reason != "" && control.Action != "pause" {
		return problem{409, reason}
	}
	if job == "" {
		if err = dates.validate(l, time.Now()); err != nil {
			return err
		}
		var full bool
		if err = tx.QueryRowContext(ctx, `SELECT count(*)>=32 FROM finance_backfill_job
			WHERE owner=$1 AND provider=$2 AND state<>'complete'`, actor, c.provider).Scan(&full); err != nil {
			return err
		}
		if full {
			return problem{409, "Finish an existing backfill before scheduling another"}
		}
		job = "backfill_" + randomID()
		_, err = tx.ExecContext(ctx, `INSERT INTO finance_backfill_job
			(id,owner,provider,source,listing,venue,currency,unit,zone,kind,start_day,end_day,basis)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			job, actor, c.provider, c.source, l.ID, l.Venue, l.Currency, l.Unit, l.Zone, l.Kind, dates.From, dates.To, dates.Basis)
		if err != nil {
			return err
		}
	} else {
		var provider, state string
		var version int
		if err = tx.QueryRowContext(ctx, `SELECT provider,state,version FROM finance_backfill_job
			WHERE id=$1 AND owner=$2 AND listing=$3 FOR UPDATE`, job, actor, l.ID).Scan(&provider, &state, &version); err != nil {
			return err
		}
		if version != control.Version || state == "complete" {
			return problem{409, "Reload the current backfill status first"}
		}
		switch control.Action {
		case "pause":
			if state == "paused" {
				return problem{409, "This backfill is already paused"}
			}
			state = "paused"
		case "resume", "restart":
			if state != "paused" {
				return problem{409, "Pause the current backfill first"}
			}
			if provider != c.provider {
				return problem{409, "The original provider is unavailable. Start a new history request"}
			}
			state = "queued"
		default:
			return bad("Choose pause, resume or restart")
		}
		// Clearing the lease fences off any reply still in flight. Restart
		// resets only the provider cursor, never prices or import receipts.
		_, err = tx.ExecContext(ctx, `UPDATE finance_backfill_job SET version=version+1,state=$2,updated_at=now(),
			lease_id=NULL,lease_until=NULL,retry_at=now(),issue='',failures=0,
			token=CASE WHEN $3 THEN '' ELSE token END,run=run+CASE WHEN $3 THEN 1 ELSE 0 END
			WHERE id=$1`, job, state, control.Action == "restart")
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO finance_backfill_request(actor,key_hash,fingerprint,job_id) VALUES($1,$2,$3,$4)`, actor, digest(key), hash, job)
	return err
}

func listBackfills(ctx context.Context, tx *sql.Tx, actor, id string) ([]backfillSummary, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,listing,source,start_day::text,end_day::text,basis,state,version,pages,attempts,
		row_count,added,unchanged,corrections,coalesce(first_day::text,''),coalesce(last_day::text,''),checksum,issue,
		CASE WHEN state='waiting' THEN retry_at END,updated_at
		FROM finance_backfill_job WHERE owner=$1 AND listing=$2
		ORDER BY (state='complete'),updated_at DESC,id LIMIT 64`, actor, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []backfillSummary{}
	for rows.Next() {
		var job backfillSummary
		if err = rows.Scan(&job.ID, &job.Listing, &job.Source, &job.From, &job.To, &job.Basis, &job.State, &job.Version,
			&job.Pages, &job.Attempts, &job.Rows, &job.Added, &job.Unchanged, &job.Corrections, &job.First, &job.Last, &job.Checksum, &job.Issue, &job.RetryAt, &job.UpdatedAt); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}
