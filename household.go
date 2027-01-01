package main

import (
	"context"
	"database/sql"
	"net/http"
	"time"
)

const householdSchema = centerSchema + recoverySchema + handoffSchema + `
CREATE TABLE IF NOT EXISTS lifeos_preferences(member text PRIMARY KEY REFERENCES members(id),body jsonb NOT NULL);
CREATE TABLE IF NOT EXISTS lifeos_access(
 member text PRIMARY KEY REFERENCES members(id),restricted boolean NOT NULL DEFAULT false,
 finance_enabled boolean NOT NULL DEFAULT true,quota_mb int NOT NULL DEFAULT 0 CHECK(quota_mb BETWEEN 0 AND 1048576),
 version int NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS lifeos_invite(
 link text PRIMARY KEY REFERENCES links(id) ON DELETE CASCADE ON UPDATE CASCADE,
 restricted boolean NOT NULL, finance_enabled boolean NOT NULL,delivery text NOT NULL
);
CREATE TABLE IF NOT EXISTS lifeos_household_event(
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,at_time timestamptz NOT NULL DEFAULT clock_timestamp(),
 actor text NOT NULL REFERENCES members(id),action text NOT NULL,target text NOT NULL
);
CREATE OR REPLACE TRIGGER household_events_guard BEFORE UPDATE OR DELETE ON lifeos_household_event
 FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
CREATE OR REPLACE FUNCTION private_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF current_setting('lifeos.restricted',true)='yes' AND NEW.body->>'visibility' IN ('member','household') AND
   EXISTS(SELECT FROM lifeos_access WHERE member=NEW.owner AND restricted) AND
   (TG_OP='INSERT' OR NEW.body IS DISTINCT FROM OLD.body) THEN
   RAISE EXCEPTION 'Restricted accounts may only add or change private entries' USING ERRCODE='PLA01';
 END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER private_only_guard BEFORE INSERT OR UPDATE ON entries FOR EACH ROW EXECUTE FUNCTION private_only();
`

func (s *server) householdRoutes(register func(string, endpoint)) {
	s.extraPackageRoutes(register)
	register("GET /api/v1/packages/history", s.packageHistory)
	register("GET /api/v1/packages/prompt", s.packagePrompt)
	register("POST /api/v1/settings/center", s.centerSettings)
	register("POST /api/v1/settings/recovery", s.recovery)
	register("POST /api/v1/handoff", s.handoff)
	register("GET /api/v1/preferences", s.preferences)
	register("PUT /api/v1/preferences", s.preferences)
	register("POST /api/v1/preferences/snapshots", s.preferenceSnapshots)
	register("POST /api/v1/preferences/favorite", s.preferences)
	register("POST /api/v1/preferences/weather", s.preferences)
	register("POST /api/v1/home-weather", s.homeWeather)
	register("GET /api/v1/settings/household", s.householdAdmin)
	register("GET /api/v1/settings/household/members/{id}/apps", s.householdAdmin)
	register("GET /api/v1/household", s.householdAdmin)
	register("POST /api/v1/household/transfer", s.householdAdmin)
	register("PUT /api/v1/household/members/{id}", s.householdAdmin)
}

func householdEvent(ctx context.Context, tx *sql.Tx, actor, action, target string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO lifeos_household_event(actor,action,target) VALUES($1,$2,$3)`, actor, action, digest("household:" + target)[:12])
	return err
}

func memberStorage(ctx context.Context, tx *sql.Tx, id string) (int64, int, error) {
	var bytes int64
	var quota int
	err := tx.QueryRowContext(ctx, `SELECT coalesce((SELECT sum(octet_length(data)) FROM uploads WHERE owner=$1),0)
 +coalesce((SELECT sum(octet_length(v.data)) FROM upload_versions v JOIN uploads u ON u.id=v.document_id WHERE u.owner=$1),0),
 coalesce((SELECT quota_mb FROM lifeos_access WHERE member=$1),0)`, id).Scan(&bytes, &quota)
	return bytes, quota, err
}

func householdDirectory(ctx context.Context, tx *sql.Tx, me member) (any, error) {
	var name string
	if err := tx.QueryRowContext(ctx, "SELECT name FROM household").Scan(&name); err != nil {
		return nil, err
	}
	st := state{Me: me, Members: []member{}, Invites: []invitation{}}
	if err := st.loadMembers(ctx, tx); err != nil {
		return nil, err
	}
	if err := st.loadInvites(ctx, tx); err != nil {
		return nil, err
	}
	return fields{"household": name, "me": me, "members": st.Members, "invites": st.Invites, "smtp": mailReady()}, nil
}

func householdOverview(ctx context.Context, tx *sql.Tx, me member, financeVisible bool) (any, error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.id,CASE WHEN a.restricted AND m.role='member' THEN 'restricted' ELSE m.role END,
 coalesce(a.finance_enabled,true),coalesce(a.quota_mb,0),coalesce(a.version,0)
 FROM members m LEFT JOIN lifeos_access a ON a.member=m.id WHERE m.active ORDER BY m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := []map[string]any{}
	for rows.Next() {
		var id, role string
		var enabled bool
		var limit, version int
		if err = rows.Scan(&id, &role, &enabled, &limit, &version); err != nil {
			return nil, err
		}
		members = append(members, map[string]any{"id": id, "role": role, "financeEnabled": enabled, "quotaMB": limit, "version": version})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	audit := []map[string]any{}
	rows, err = tx.QueryContext(ctx, "SELECT at_time,action,target FROM lifeos_household_event ORDER BY seq DESC LIMIT 40")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var at time.Time
		var action, target string
		if err = rows.Scan(&at, &action, &target); err != nil {
			return nil, err
		}
		audit = append(audit, map[string]any{"at": at, "action": action, "target": target})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	server := fields{"revision": revision}
	out := fields{"members": members, "server": server, "audit": audit}
	// These counters belong to Finance. Do not even query them with a locked ledger.
	if financeVisible {
		bytes, quota, err := memberStorage(ctx, tx, me.ID)
		if err != nil {
			return nil, err
		}
		out["storage"] = fields{"usedBytes": bytes, "quotaMB": quota}
		var waiting, failed int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE state IN ('queued','running','waiting')),count(*) FILTER(WHERE state='paused' AND issue<>'') FROM finance_backfill_job`).Scan(&waiting, &failed); err != nil {
			return nil, err
		}
		server["pendingJobs"], server["failedJobs"] = waiting, failed
	}
	backupStatus(server, time.Now())
	return out, nil
}

func (s *server) householdAdmin(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	if r.Method != "GET" {
		if err := s.limit(ctx, "household-admin:"+sessionDigest(r), 12); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
		return nil, err
	}
	me, err := sessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if me.Role != "owner" {
		return nil, forbidden
	}
	if r.Method == "GET" {
		if r.Pattern == "GET /api/v1/settings/household/members/{id}/apps" {
			return householdApps(ctx, tx, me.ID, sessionDigest(r), r.PathValue("id"))
		}
		if r.URL.Path == "/api/v1/settings/household" {
			return householdDirectory(ctx, tx, me)
		}
		lock, err := financeLock(ctx, tx, me.ID, sessionDigest(r))
		if err != nil {
			return nil, err
		}
		return householdOverview(ctx, tx, me, !lock.Locked)
	}
	var in struct {
		ID, Role, CurrentPassword, Code, Confirmation string
		FinanceEnabled                                *bool
		QuotaMB, Version                              int
	}
	if err = decode(r, &in); err != nil {
		return nil, err
	}
	var hash string
	if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
		return nil, err
	}
	if !passwordValid(in.CurrentPassword) || !s.matches(in.CurrentPassword, hash) {
		return nil, bad("Check the current password")
	}
	if err = s.verifyFactor(ctx, tx, me.ID, in.Code); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	action := "member-access"
	if r.Method == "POST" {
		id = in.ID
		action = "ownership-transfer"
	}
	var email string
	var version int
	var restricted, enabled bool
	err = tx.QueryRowContext(ctx, `SELECT email,coalesce(a.version,0),coalesce(a.restricted,false),coalesce(a.finance_enabled,true)
 FROM members m LEFT JOIN lifeos_access a ON a.member=m.id WHERE m.id=$1 AND active AND role='member' FOR UPDATE OF m`, id).Scan(&email, &version, &restricted, &enabled)
	if err != nil {
		return nil, err
	}
	if action == "ownership-transfer" {
		if email != in.Confirmation || restricted || !enabled {
			return nil, bad("Confirm the email of an active adult member with Finance access")
		}
		if _, err = tx.ExecContext(ctx, "UPDATE members SET role='member' WHERE id=$1", me.ID); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE members SET role='owner' WHERE id=$1", id); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1 OR (member=$2 AND digest<>$3)", id, me.ID, sessionDigest(r)); err != nil {
			return nil, err
		}
	} else {
		if version != in.Version {
			return nil, problem{409, "Household access has changed. Reload and try again."}
		}
		if in.Role != "member" && in.Role != "restricted" || in.FinanceEnabled == nil || in.QuotaMB < 0 || in.QuotaMB > 1048576 {
			return nil, bad("Choose a role, app access and storage limit")
		}
		// Do not silently privatize another person's shared items on a role change.
		if in.Role == "restricted" && !restricted {
			var sharing bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM entries WHERE owner=$1 AND body->>'visibility' IN ('household','member')
     AND body->>'kind' IN ('certificate','recurring','stock','gold','silver') AND (body ? 'nextDate' OR body->>'subtype'='brokerage' AND body->>'quantity'<>'0'))`, id).Scan(&sharing); err != nil {
				return nil, err
			}
			if sharing {
				return nil, problem{409, "The member needs to resolve shared schedules or open positions first"}
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_access(member,restricted,finance_enabled,quota_mb) VALUES($1,$2,$3,$4)
  ON CONFLICT(member) DO UPDATE SET restricted=excluded.restricted,finance_enabled=excluded.finance_enabled,quota_mb=excluded.quota_mb,version=lifeos_access.version+1`, id, in.Role == "restricted", *in.FinanceEnabled, in.QuotaMB)
		if err != nil {
			return nil, err
		}
		if !*in.FinanceEnabled {
			if _, err = tx.ExecContext(ctx, pauseSchedules+" AND owner=$1", id); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE member=$1 AND app='finance'", id); err != nil {
				return nil, err
			}
		}
	}
	if err = householdEvent(ctx, tx, me.ID, action, id); err != nil {
		return nil, err
	}
	return done, tx.Commit()
}
