package storage

import (
	"database/sql"
	"errors"
	"lifeos/backend/household"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	"lifeos/backend/packages"
	shieldpkg "lifeos/backend/shield"
	"net/http"
	"strings"
)

func RegisterApp(s *platform.Server, register func(string, platform.Endpoint), app string, actions []string, handle func(platform.AppRequest, string, *http.Request) (any, error)) {
	root := "/api/v1/" + app + "/"
	for _, op := range []string{"access", "policy", "pin", "unlock", "lock"} {
		register("POST "+root+op, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			return appGate(s, r, app, op)
		})
	}
	if _, ok := packages.RecordModules[app]; ok {
		actions = append(actions, "package")
	}
	for _, op := range actions {
		register("POST "+root+op, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			ctx := r.Context()
			tx, err := s.Db.BeginTx(ctx, nil)
			if err != nil {
				return nil, err
			}
			defer tx.Rollback()
			a, err := s.AppSession(ctx, tx, r, app)
			if err != nil {
				return nil, err
			}
			if err = a.Check(); err != nil {
				return nil, err
			}
			var out any
			if op == "package" {
				out, err = packages.ImportRecords(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: a}, r)
			} else {
				out, err = handle(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: a}, op, r)
			}
			if err != nil {
				return nil, err
			}
			if err = a.Check(); err != nil {
				return nil, err
			}
			err = tx.Commit()
			if err == nil && app == "shield" && (op == "profile" || op == "revoke" || op == "enroll" || op == "rotate" || op == "rule" || op == "source") {
				select {
				case shieldpkg.ShieldChanged <- struct{}{}:
				default:
				}
			}
			return out, err
		})
	}
	register("GET "+root+"file/{token}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, serveAppFile(s, w, r, app) })
}

func appGate(s *platform.Server, r *http.Request, app, action string) (any, error) {
	ctx := r.Context()
	var in platform.AppSecurityInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	key := platform.SessionDigest(r)
	if action == "pin" || action == "unlock" {
		var member string
		if err := s.Db.QueryRowContext(ctx, "SELECT member FROM sessions WHERE digest=$1 AND expires>now()", key).Scan(&member); err != nil {
			return nil, platform.Unauthenticated
		}
		for _, bucket := range []string{key, member} {
			if err := s.Limit(ctx, "app/"+app+"/"+action+"/"+bucket, 8); err != nil {
				return nil, err
			}
		}
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := s.AppSession(ctx, tx, r, app)
	if err != nil {
		return nil, err
	}
	if app == "mind" && (action == "lock" || action == "unlock") {
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE app=$1 AND session_key=$2", platform.MindJournal, key); err != nil {
			return nil, err
		}
	}
	if action == "lock" {
		if app == "music" {
			if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_podcast_ticket WHERE session_key=$1", key); err != nil {
				return nil, err
			}
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_file_ticket WHERE app=$1 AND session_key=$2", app, key); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE app=$1 AND session_key=$2", app, key); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	if !a.Allowed {
		return nil, platform.Forbidden
	}
	switch action {
	case "access":
		result := platform.Fields{"member": a.ID, "name": a.Name, "owner": a.Role == "owner", "restricted": a.Restricted, "pinEnabled": a.Protected, "locked": a.Locked, "quotaMB": a.Quota, "device": platform.DeviceID(a.Session), "expiresAt": a.Until}
		if a.Role == "owner" && !a.Locked && app != platform.MindJournal {
			rows, e := tx.QueryContext(ctx, `SELECT m.id,m.name,coalesce(p.enabled,NOT coalesce(l.restricted,false)),coalesce(p.quota_mb,2048),coalesce(p.revision,0)
    FROM members m LEFT JOIN lifeos_app_policy p ON p.app=$1 AND p.member=m.id
    LEFT JOIN lifeos_access l ON l.member=m.id WHERE m.active AND m.id<>$2 ORDER BY m.name`, app, a.ID)
			if e != nil {
				return nil, e
			}
			defer rows.Close()
			people := []platform.Fields{}
			for rows.Next() {
				var id, name string
				var enabled bool
				var mb, v int
				if err = rows.Scan(&id, &name, &enabled, &mb, &v); err != nil {
					return nil, err
				}
				people = append(people, platform.Fields{"member": id, "name": name, "enabled": enabled, "quotaMB": platform.EffectiveAppQuota(app, mb), "version": v})
			}
			if err = rows.Err(); err != nil {
				return nil, err
			}
			result["members"] = people
		}
		return result, nil
	case "policy":
		if a.Role != "owner" || a.ID == in.Member || a.Locked || app == platform.MindJournal {
			return nil, platform.Forbidden
		}
		// The legacy schema requires a positive quota. Keep accepting old
		// clients' policy forms, but no stored value can cap Academy.
		if platform.AcademyStorage(app) {
			in.Quota = 2048
		}
		if in.Quota < 1 || in.Quota > 1048576 {
			return nil, platform.Bad("Check the member storage limit")
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO lifeos_app_policy(app,member,enabled,quota_mb)
    SELECT $1,id,$3,$4 FROM members WHERE active AND id=$2 AND ($5::int=0 OR EXISTS(SELECT FROM lifeos_app_policy WHERE app=$1 AND member=$2))
    ON CONFLICT(app,member) DO UPDATE SET enabled=$3,quota_mb=$4,revision=lifeos_app_policy.revision+1 WHERE lifeos_app_policy.revision=$5`, app, in.Member, in.Enabled, in.Quota, in.Version)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, platform.Problem{Code: 409, Text: "Reload member access before saving"}
		}
		if err = platform.AppRevoke(ctx, tx, app, in.Member); err != nil {
			return nil, err
		}
		if err = household.HouseholdEvent(ctx, tx, a.ID, app+"-access", in.Member); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	case "pin", "unlock":
		proofApp := app
		material, e := platform.AppProof(proofApp, a.ID, "pin", in.PIN)
		if e != nil {
			return nil, e
		}
		if action == "pin" {
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", a.ID).Scan(&hash); err != nil {
				return nil, err
			}
			if !platform.PasswordValid(in.Password) || !s.Matches(in.Password, hash) {
				return nil, platform.Bad("Check your password")
			}
			if err = identitymodel.VerifyFactor(s, ctx, tx, a.ID, in.Code); err != nil {
				return nil, err
			}
			if in.PIN != in.Confirmation || in.PIN != "" && (len(in.PIN) < 6 || len(in.PIN) > 12 || strings.Trim(in.PIN, "0123456789") != "") {
				return nil, platform.Bad("Enter the same PIN of 6 to 12 digits twice")
			}
			if err = platform.AppRevoke(ctx, tx, app, a.ID); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_lock WHERE app=$1 AND member=$2", app, a.ID); err != nil {
				return nil, err
			}
			if in.PIN == "" {
				return platform.Done, tx.Commit()
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO lifeos_app_lock(member,app,verifier) VALUES($1,$2,$3)", a.ID, app, s.Hash(material, platform.RandomID())); err != nil {
				return nil, err
			}
		} else {
			var hash string
			var hits int
			err = tx.QueryRowContext(ctx, "SELECT verifier,failures FROM lifeos_app_lock WHERE member=$1 AND app=$2 FOR UPDATE", a.ID, app).Scan(&hash, &hits)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, platform.Missing
			}
			if err != nil {
				return nil, err
			}
			if hits >= 8 {
				return nil, platform.Problem{Code: 403, Text: "Reset this PIN using your account password"}
			}
			if !s.Matches(material, hash) {
				if _, err = tx.ExecContext(ctx, "UPDATE lifeos_app_lock SET failures=failures+1 WHERE app=$1 AND member=$2", app, a.ID); err != nil {
					return nil, err
				}
				if err = tx.Commit(); err != nil {
					return nil, err
				}
				return nil, platform.Bad("Check your PIN")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE lifeos_app_lock SET failures=0 WHERE app=$1 AND member=$2", app, a.ID); err != nil {
				return nil, err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_app_grant(session_key,member,app,expires) VALUES($1,$2,$3,clock_timestamp()+interval '30 minutes')
   ON CONFLICT(session_key,app) DO UPDATE SET expires=excluded.expires`, a.Session, a.ID, app)
		if err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	return nil, platform.Missing
}
