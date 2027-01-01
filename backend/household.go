package backend

import (
	"context"
	"database/sql"
	homemodel "lifeos/backend/home/model"
	householdpkg "lifeos/backend/household"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	packagespkg "lifeos/backend/packages"
	"lifeos/backend/profile"
	profileservice "lifeos/backend/profile/service"
	"lifeos/backend/routing"
	"lifeos/backend/serverinfo"
	"lifeos/backend/syncdata"
	"net/http"
	"time"
)

func householdRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	packagespkg.ExtraPackageRoutes(s, register)
	register("GET /api/v1/packages/history", platform.BindEndpoint(s, packagespkg.PackageHistory))
	register("GET /api/v1/packages/prompt", platform.BindEndpoint(s, packagePrompt))
	register("POST /api/v1/settings/center", platform.BindEndpoint(s, profile.CenterSettings))
	register("POST /api/v1/settings/recovery", platform.BindEndpoint(s, syncdata.Recovery))
	register("POST /api/v1/handoff", platform.BindEndpoint(s, syncdata.Handoff))
	register("GET /api/v1/preferences", platform.BindEndpoint(s, profile.Preferences))
	register("PUT /api/v1/preferences", platform.BindEndpoint(s, profile.Preferences))
	register("POST /api/v1/preferences/snapshots", platform.BindEndpoint(s, profileservice.PreferenceSnapshots))
	register("POST /api/v1/preferences/favorite", platform.BindEndpoint(s, profile.Preferences))
	register("POST /api/v1/preferences/weather", platform.BindEndpoint(s, profile.Preferences))
	register("POST /api/v1/home-weather", platform.BindEndpoint(s, homemodel.HomeWeather))
	register("GET /api/v1/settings/household", platform.BindEndpoint(s, householdAdmin))
	register("GET /api/v1/settings/household/members/{id}/apps", platform.BindEndpoint(s, householdAdmin))
	register("GET /api/v1/household", platform.BindEndpoint(s, householdAdmin))
	register("POST /api/v1/household/transfer", platform.BindEndpoint(s, householdAdmin))
	register("PUT /api/v1/household/members/{id}", platform.BindEndpoint(s, householdAdmin))
}

func householdOverview(ctx context.Context, tx *sql.Tx, me platform.Member, financeVisible bool) (any, error) {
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
	server := platform.Fields{"revision": revision}
	out := platform.Fields{"members": members, "server": server, "audit": audit}
	// These counters belong to Finance. Do not even query them with a locked ledger.
	if financeVisible {
		bytes, quota, err := householdpkg.MemberStorage(ctx, tx, me.ID)
		if err != nil {
			return nil, err
		}
		out["storage"] = platform.Fields{"usedBytes": bytes, "quotaMB": quota}
		var waiting, failed int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE state IN ('queued','running','waiting')),count(*) FILTER(WHERE state='paused' AND issue<>'') FROM finance_backfill_job`).Scan(&waiting, &failed); err != nil {
			return nil, err
		}
		server["pendingJobs"], server["failedJobs"] = waiting, failed
	}
	serverinfo.BackupStatus(server, time.Now())
	return out, nil
}

func householdAdmin(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	if r.Method != "GET" {
		if err := s.Limit(ctx, "household-admin:"+platform.SessionDigest(r), 12); err != nil {
			return nil, err
		}
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
		return nil, err
	}
	me, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if me.Role != "owner" {
		return nil, platform.Forbidden
	}
	if r.Method == "GET" {
		if r.Pattern == "GET /api/v1/settings/household/members/{id}/apps" {
			return householdpkg.HouseholdApps(ctx, tx, me.ID, platform.SessionDigest(r), r.PathValue("id"))
		}
		if r.URL.Path == "/api/v1/settings/household" {
			return householdpkg.HouseholdDirectory(ctx, tx, me)
		}
		lock, err := platform.FinanceLock(ctx, tx, me.ID, platform.SessionDigest(r))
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
	if err = platform.Decode(r, &in); err != nil {
		return nil, err
	}
	var hash string
	if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
		return nil, err
	}
	if !platform.PasswordValid(in.CurrentPassword) || !s.Matches(in.CurrentPassword, hash) {
		return nil, platform.Bad("Check the current password")
	}
	if err = identitymodel.VerifyFactor(s, ctx, tx, me.ID, in.Code); err != nil {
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
			return nil, platform.Bad("Confirm the email of an active adult member with Finance access")
		}
		if _, err = tx.ExecContext(ctx, "UPDATE members SET role='member' WHERE id=$1", me.ID); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE members SET role='owner' WHERE id=$1", id); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1 OR (member=$2 AND digest<>$3)", id, me.ID, platform.SessionDigest(r)); err != nil {
			return nil, err
		}
	} else {
		if version != in.Version {
			return nil, platform.Problem{Code: 409, Text: "Household access has changed. Reload and try again."}
		}
		if in.Role != "member" && in.Role != "restricted" || in.FinanceEnabled == nil || in.QuotaMB < 0 || in.QuotaMB > 1048576 {
			return nil, platform.Bad("Choose a role, app access and storage limit")
		}
		// Do not silently privatize another person's shared items on a role change.
		if in.Role == "restricted" && !restricted {
			var sharing bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM entries WHERE owner=$1 AND body->>'visibility' IN ('household','member')
     AND body->>'kind' IN ('certificate','recurring','stock','gold','silver') AND (body ? 'nextDate' OR body->>'subtype'='brokerage' AND body->>'quantity'<>'0'))`, id).Scan(&sharing); err != nil {
				return nil, err
			}
			if sharing {
				return nil, platform.Problem{Code: 409, Text: "The member needs to resolve shared schedules or open positions first"}
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_access(member,restricted,finance_enabled,quota_mb) VALUES($1,$2,$3,$4)
  ON CONFLICT(member) DO UPDATE SET restricted=excluded.restricted,finance_enabled=excluded.finance_enabled,quota_mb=excluded.quota_mb,version=lifeos_access.version+1`, id, in.Role == "restricted", *in.FinanceEnabled, in.QuotaMB)
		if err != nil {
			return nil, err
		}
		if !*in.FinanceEnabled {
			if _, err = tx.ExecContext(ctx, routing.PauseSchedules+" AND owner=$1", id); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE member=$1 AND app='finance'", id); err != nil {
				return nil, err
			}
		}
	}
	if err = householdpkg.HouseholdEvent(ctx, tx, me.ID, action, id); err != nil {
		return nil, err
	}
	return platform.Done, tx.Commit()
}
