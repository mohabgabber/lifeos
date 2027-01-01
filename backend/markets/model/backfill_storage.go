package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"time"
)

const BackfillSchema = `
CREATE TABLE IF NOT EXISTS finance_backfill_job (
  id text PRIMARY KEY,
  owner text NOT NULL REFERENCES members(id),
  provider text NOT NULL,
  source text NOT NULL,
  listing text NOT NULL,
  venue text NOT NULL,
  currency text NOT NULL,
  unit text NOT NULL,
  zone text NOT NULL,
  kind text NOT NULL,
  start_day date NOT NULL,
  end_day date NOT NULL CHECK(end_day>=start_day AND end_day-start_day<3660),
  basis text NOT NULL CHECK(basis IN ('raw','adjusted')),
  state text NOT NULL DEFAULT 'queued' CHECK(state IN ('queued','running','waiting','paused','complete')),
  version int NOT NULL DEFAULT 1,
  run int NOT NULL DEFAULT 1,
  token text NOT NULL DEFAULT '' CHECK(length(token)<=512),
  attempts int NOT NULL DEFAULT 0,
  failures int NOT NULL DEFAULT 0,
  pages int NOT NULL DEFAULT 0,
  row_count int NOT NULL DEFAULT 0,
  added int NOT NULL DEFAULT 0,
  corrections int NOT NULL DEFAULT 0,
  unchanged int NOT NULL DEFAULT 0,
  first_day date,
  last_day date,
  checksum text NOT NULL DEFAULT '',
  issue text NOT NULL DEFAULT '',
  retry_at timestamptz NOT NULL DEFAULT now(),
  lease_id text,
  lease_until timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK(row_count=added+corrections+unchanged),
  CHECK((state='running')=(lease_id IS NOT NULL AND lease_until IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS active_history_request ON finance_backfill_job(provider,listing,basis,start_day,end_day)
  WHERE state<>'complete';
CREATE INDEX IF NOT EXISTS pending_history_request ON finance_backfill_job(provider,retry_at)
  WHERE state IN ('queued','running','waiting');
CREATE TABLE IF NOT EXISTS finance_backfill_request (
  actor text NOT NULL REFERENCES members(id),
  key_hash text NOT NULL,
  fingerprint text NOT NULL,
  job_id text NOT NULL REFERENCES finance_backfill_job(id),
  PRIMARY KEY(actor,key_hash)
);
CREATE TABLE IF NOT EXISTS finance_backfill_gate (
  provider text PRIMARY KEY,
  next_at timestamptz NOT NULL DEFAULT now(),
  lease_id text
);
-- Persist the reservation before dispatch. A crash, provider denial or
-- rejected response still consumes its slot in the rolling quota.
CREATE TABLE IF NOT EXISTS finance_backfill_attempt (
  id text PRIMARY KEY,
  provider text NOT NULL,
  job_id text NOT NULL REFERENCES finance_backfill_job(id),
  run int NOT NULL,
  cursor_hash text NOT NULL,
  started_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS backfill_rolling_quota ON finance_backfill_attempt(provider,started_at DESC);
CREATE TABLE IF NOT EXISTS finance_backfill_result (
  attempt_id text PRIMARY KEY REFERENCES finance_backfill_attempt(id),
  job_id text NOT NULL REFERENCES finance_backfill_job(id),
  run int NOT NULL,
  outcome text NOT NULL CHECK(outcome IN ('accepted','waiting','paused','discarded')),
  http_status int NOT NULL,
  checksum text NOT NULL,
  page_hash text NOT NULL,
  cursor_hash text NOT NULL,
  next_hash text NOT NULL,
  first_day date,
  last_day date,
  row_count int NOT NULL,
  added int NOT NULL,
  corrections int NOT NULL,
  unchanged int NOT NULL,
  issue text NOT NULL,
  retry_at timestamptz,
  published_at timestamptz,
  finished_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE UNIQUE INDEX IF NOT EXISTS once_per_backfill_cursor ON finance_backfill_result(job_id,run,cursor_hash)
  WHERE outcome='accepted';
CREATE INDEX IF NOT EXISTS backfill_page_digest ON finance_backfill_result(job_id,run,page_hash)
  WHERE outcome='accepted';
CREATE OR REPLACE TRIGGER immutable_backfill_request BEFORE UPDATE OR DELETE ON finance_backfill_request
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
CREATE OR REPLACE TRIGGER immutable_backfill_attempt BEFORE UPDATE OR DELETE ON finance_backfill_attempt
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
CREATE OR REPLACE TRIGGER immutable_backfill_result BEFORE UPDATE OR DELETE ON finance_backfill_result
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
`

func BackfillQuota(ctx context.Context, tx *sql.Tx, c BackfillConfig) (int, *time.Time, error) {
	var used int
	var next *time.Time
	err := tx.QueryRowContext(ctx, `WITH recent AS (
		  SELECT count(*) AS calls,min(started_at)+interval '24 hours' AS reset_at
		  FROM finance_backfill_attempt WHERE provider=$1 AND started_at>now()-interval '24 hours'
		), eligible AS (
		  SELECT calls,greatest((SELECT next_at FROM finance_backfill_gate WHERE provider=$1),
			CASE WHEN calls>=$2 THEN reset_at END) AS available FROM recent
		) SELECT calls,CASE WHEN available>now() THEN available END FROM eligible`, c.provider, c.Limit).Scan(&used, &next)
	return used, next, err
}

type BackfillTicket struct {
	BackfillRange
	Listing
	job, owner, Lease, Cursor string `json:"-"`
	run, failures             int
}

// Only one outstanding call per provider across replicas. Both the provider
// and job leases expire if a worker stops before recording its response.
func ReserveBackfill(s *platform.Server, ctx context.Context, c BackfillConfig) (BackfillTicket, error) {
	var ticket BackfillTicket
	if c.Reason != "" || c.provider == "" {
		return ticket, nil
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return ticket, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO finance_backfill_gate(provider) VALUES($1) ON CONFLICT DO NOTHING`, c.provider); err != nil {
		return ticket, err
	}
	var available bool
	err = tx.QueryRowContext(ctx, `SELECT next_at<=now() FROM finance_backfill_gate WHERE provider=$1 FOR UPDATE SKIP LOCKED`, c.provider).Scan(&available)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !available {
		return ticket, nil
	}
	if err != nil {
		return ticket, err
	}
	used, _, err := BackfillQuota(ctx, tx, c)
	if err != nil || used >= c.Limit {
		return ticket, err
	}
	err = tx.QueryRowContext(ctx, `SELECT j.id,j.owner,j.listing,j.venue,j.currency,j.unit,j.zone,j.kind,j.start_day::text,j.end_day::text,
		j.basis,j.token,j.run,j.failures FROM finance_backfill_job j
		JOIN members m ON m.id=j.owner AND m.active AND m.role='owner'
		WHERE j.provider=$1 AND j.venue=ANY($2::text[]) AND j.source=$3
		AND j.state IN ('queued','waiting','running') AND j.retry_at<=now()
		AND (j.lease_until IS NULL OR j.lease_until<=now())
		ORDER BY j.retry_at,j.updated_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`, c.provider, c.markets, c.Source).
		Scan(&ticket.job, &ticket.owner, &ticket.ID, &ticket.Venue, &ticket.Currency, &ticket.Unit, &ticket.Zone, &ticket.Kind,
			&ticket.From, &ticket.To, &ticket.Basis, &ticket.Cursor, &ticket.run, &ticket.failures)
	if errors.Is(err, sql.ErrNoRows) {
		return ticket, nil
	}
	if err != nil {
		return ticket, err
	}
	ticket.Lease = platform.RandomID()
	if _, err = tx.ExecContext(ctx, `UPDATE finance_backfill_gate SET next_at=now()+interval '1 minute',lease_id=$2 WHERE provider=$1`, c.provider, ticket.Lease); err != nil {
		return ticket, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE finance_backfill_job SET state='running',attempts=attempts+1,version=version+1,
		lease_until=now()+interval '1 minute',lease_id=$2,updated_at=now() WHERE id=$1`, ticket.job, ticket.Lease); err != nil {
		return ticket, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO finance_backfill_attempt(id,provider,job_id,run,cursor_hash) VALUES($1,$2,$3,$4,$5)`,
		ticket.Lease, c.provider, ticket.job, ticket.run, platform.Digest(ticket.Cursor)); err != nil {
		return ticket, err
	}
	return ticket, tx.Commit()
}

type BackfillPage struct {
	Bars                        []HistoryPoint `json:"-"`
	Status                      int            `json:"-"`
	Checksum, hash, Next, Issue string         `json:"-"`
	Retry                       bool           `json:"-"`
	NotBefore, published        *time.Time     `json:"-"`
}

type backfillCounts struct {
	first, last                   string
	added, unchanged, corrections int
}

func storeBackfillBars(ctx context.Context, tx *sql.Tx, c BackfillConfig, t BackfillTicket, p *BackfillPage) (backfillCounts, error) {
	var counts backfillCounts
	var repeated, total int
	var loop bool
	err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE page_hash=$3),count(*),coalesce(bool_or(cursor_hash=$4),false)
		FROM finance_backfill_result WHERE job_id=$1 AND run=$2 AND outcome='accepted'`,
		t.job, t.run, p.hash, platform.Digest(p.Next)).Scan(&repeated, &total, &loop)
	if err != nil {
		return counts, err
	}
	if p.Next != "" && (loop || p.Next == t.Cursor || repeated >= 2 || total >= 3662) {
		p.Issue = "The provider repeated a page or cursor. Check the source before restarting."
		return counts, nil
	}
	if len(p.Bars) == 0 {
		return counts, nil
	}
	counts.first, counts.last = p.Bars[0].Date, p.Bars[len(p.Bars)-1].Date
	if repeated > 0 {
		// Some providers replay an acknowledged page under a fresh cursor.
		// Never turn that replay into a revision of a newer correction.
		counts.unchanged = len(p.Bars)
		return counts, nil
	}
	data, err := json.Marshal(p.Bars)
	if err != nil {
		return counts, err
	}
	err = tx.QueryRowContext(ctx, `WITH changes AS MATERIALIZED (
		SELECT retain_price($1,$2,$3,(bar->>'at')::timestamptz,(bar->>'date')::date,'imported',
			(bar->>'close')::numeric,NULL,(bar->>'open')::numeric,(bar->>'high')::numeric,
			(bar->>'low')::numeric,(bar->>'volume')::numeric,$4,false) AS action
		FROM jsonb_array_elements($5::jsonb) bar)
		SELECT count(*) FILTER(WHERE action='added'),count(*) FILTER(WHERE action='unchanged'),
		count(*) FILTER(WHERE action='correction') FROM changes`, t.ID, "Backfill · "+c.Source, t.Basis, t.owner, data).
		Scan(&counts.added, &counts.unchanged, &counts.corrections)
	return counts, err
}

// Prices, audit receipt, and the new cursor commit as a single unit. A
// cancelled, expired, or superseded lease can never publish its page.
func FinishBackfill(s *platform.Server, ctx context.Context, c BackfillConfig, t BackfillTicket, p BackfillPage) error {
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var gate string
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(lease_id,'') FROM finance_backfill_gate WHERE provider=$1 FOR UPDATE`, c.provider).Scan(&gate); err != nil {
		return err
	}
	var valid bool
	var now time.Time
	err = tx.QueryRowContext(ctx, `SELECT clock_timestamp(),state='running' AND coalesce(lease_id,'')=$2 AND lease_until>clock_timestamp()
		AND EXISTS(SELECT FROM members WHERE id=owner AND role='owner' AND active)
		FROM finance_backfill_job WHERE id=$1 FOR UPDATE`, t.job, t.Lease).Scan(&now, &valid)
	if err != nil {
		return err
	}
	outcome := "discarded"
	var retryAt *time.Time
	var counts backfillCounts
	if valid && gate == t.Lease {
		if p.Issue == "" {
			counts, err = storeBackfillBars(ctx, tx, c, t, &p)
			if err != nil {
				return err
			}
		}
		if p.Issue != "" {
			outcome = "paused"
			if p.Retry && t.failures < 5 {
				outcome = "waiting"
				after := now.Add(30 * time.Second << t.failures)
				if p.NotBefore != nil && p.NotBefore.After(after) {
					after = *p.NotBefore
				}
				retryAt = &after
			}
			_, err = tx.ExecContext(ctx, `UPDATE finance_backfill_job SET state=$2,issue=$3,retry_at=coalesce($4,now()),
				checksum=$5,failures=failures+1,version=version+1,lease_id=NULL,lease_until=NULL,updated_at=now()
				WHERE id=$1`, t.job, outcome, p.Issue, retryAt, p.Checksum)
		} else {
			outcome = "accepted"
			_, err = tx.ExecContext(ctx, `UPDATE finance_backfill_job SET state=CASE WHEN $2='' THEN 'complete' ELSE 'queued' END,
				token=$2,checksum=$3,pages=pages+1,failures=0,issue='',retry_at=now(),version=version+1,
				lease_id=NULL,lease_until=NULL,updated_at=now(),first_day=least(first_day,nullif($4,'')::date),
				last_day=greatest(last_day,nullif($5,'')::date),row_count=row_count+$6,
				added=added+$7,unchanged=unchanged+$8,corrections=corrections+$9 WHERE id=$1`,
				t.job, p.Next, p.Checksum, counts.first, counts.last, len(p.Bars), counts.added, counts.unchanged, counts.corrections)
		}
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO finance_backfill_result
		(attempt_id,job_id,run,outcome,http_status,checksum,page_hash,cursor_hash,next_hash,first_day,last_day,
		row_count,added,unchanged,corrections,issue,retry_at,published_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,'')::date,nullif($11,'')::date,$12,$13,$14,$15,$16,$17,$18)`,
		t.Lease, t.job, t.run, outcome, p.Status, p.Checksum, p.hash, platform.Digest(t.Cursor), platform.Digest(p.Next), counts.first, counts.last,
		len(p.Bars), counts.added, counts.unchanged, counts.corrections, p.Issue, retryAt, p.published)
	if err != nil {
		return err
	}
	if gate == t.Lease {
		_, err = tx.ExecContext(ctx, `UPDATE finance_backfill_gate SET lease_id=NULL,
			next_at=greatest(clock_timestamp()+interval '15 seconds',$2::timestamptz,$3::timestamptz) WHERE provider=$1`,
			c.provider, p.NotBefore, retryAt)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
