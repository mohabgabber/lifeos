package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Academy still uses distinct storage namespaces so existing encrypted
// libraries do not need migration. None has an aggregate storage quota.
func academyStorage(app string) bool {
	return app == "learning" || app == "research" || app == "academy"
}

func effectiveAppQuota(app string, mb int) int {
	if academyStorage(app) {
		return 0
	}
	return mb
}

type appSession struct {
	member
	App, Session               string
	Allowed, Protected, Locked bool
	Until                      time.Time
	Quota, CinemaAge           int
}

type appRequest struct {
	ctx context.Context
	tx  *sql.Tx
	appSession
}

type appSecurityInput struct {
	Member       string `json:"member"`
	Enabled      bool   `json:"enabled"`
	Quota        int    `json:"quotaMB"`
	Version      int    `json:"version"`
	PIN          string `json:"pin"`
	Confirmation string `json:"confirmation"`
	Password     string `json:"currentPassword"`
	Code         string `json:"code"`
}

type fields = map[string]any

func appProof(app, subject, purpose, value string) (string, error) {
	secret, err := securityKey("apps/" + app + "/" + subject + "/" + purpose)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, secret)
	_, _ = m.Write([]byte(value))
	return base64.StdEncoding.EncodeToString(m.Sum(nil)), nil
}
func appSeal(app, owner, scope string, raw []byte, encrypt bool) ([]byte, error) {
	key, err := securityKey("apps/" + app + "/" + owner + "/storage")
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	if encrypt {
		return box.Seal(nil, nil, raw, []byte(scope)), nil
	}
	return box.Open(nil, nil, raw, []byte(scope))
}

func (s *server) appSession(ctx context.Context, tx *sql.Tx, r *http.Request, app string) (appSession, error) {
	who, err := sessionMember(ctx, tx, r)
	a := appSession{member: who, Session: sessionDigest(r), App: app}
	if err != nil {
		return a, err
	}
	return s.appPolicy(ctx, tx, a)
}

// Apply the same policy after a session has been verified by the caller.
func (s *server) appPolicy(ctx context.Context, tx *sql.Tx, a appSession) (appSession, error) {
	app := a.App
	var grant sql.NullTime
	err := tx.QueryRowContext(ctx, `SELECT s.expires,coalesce(l.restricted,false),coalesce(p.enabled,NOT coalesce(l.restricted,false)),coalesce(p.quota_mb,2048),
   k.member IS NOT NULL,g.expires FROM sessions s
   LEFT JOIN lifeos_access l ON l.member=s.member
   LEFT JOIN lifeos_app_policy p ON p.app=$2 AND p.member=s.member
   LEFT JOIN lifeos_app_lock k ON k.member=s.member AND k.app=$2
   LEFT JOIN lifeos_app_grant g ON g.member=k.member AND g.app=$2 AND g.session_key=s.digest AND g.expires>clock_timestamp()
   WHERE s.digest=$1 AND s.member=$3 AND s.expires>now()`, a.Session, app, a.ID).Scan(&a.Until, &a.Restricted, &a.Allowed, &a.Quota, &a.Protected, &grant)
	if err != nil {
		return a, err
	}
	a.Quota = effectiveAppQuota(app, a.Quota)
	if grant.Valid && grant.Time.Before(a.Until) {
		a.Until = grant.Time
	}
	a.Locked = a.Protected && !grant.Valid
	if a.Role == "owner" {
		a.Allowed = true
	}
	if app == mindJournal {
		parent, e := s.appPolicy(ctx, tx, appSession{member: a.member, Session: a.Session, App: "mind"})
		if e != nil {
			return a, e
		}
		if e = parent.check(); e != nil {
			return a, e
		}
		a.Allowed = parent.Allowed
		if parent.Until.Before(a.Until) {
			a.Until = parent.Until
		}
	}
	return a, nil
}

func (a appSession) check() error {
	if !a.Allowed {
		return forbidden
	}
	if a.Locked || !time.Now().Before(a.Until) {
		return problem{423, "Unlock this app to continue"}
	}
	return nil
}
func (s *server) registerApp(register func(string, endpoint), app string, actions []string, handle func(appRequest, string, *http.Request) (any, error)) {
	root := "/api/v1/" + app + "/"
	for _, op := range []string{"access", "policy", "pin", "unlock", "lock"} {
		register("POST "+root+op, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			return s.appGate(r, app, op)
		})
	}
	if _, ok := recordModules[app]; ok {
		actions = append(actions, "package")
	}
	for _, op := range actions {
		register("POST "+root+op, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			ctx := r.Context()
			tx, err := s.db.BeginTx(ctx, nil)
			if err != nil {
				return nil, err
			}
			defer tx.Rollback()
			a, err := s.appSession(ctx, tx, r, app)
			if err != nil {
				return nil, err
			}
			if err = a.check(); err != nil {
				return nil, err
			}
			var out any
			if op == "package" {
				out, err = importRecords(appRequest{ctx, tx, a}, r)
			} else {
				out, err = handle(appRequest{ctx, tx, a}, op, r)
			}
			if err != nil {
				return nil, err
			}
			if err = a.check(); err != nil {
				return nil, err
			}
			err = tx.Commit()
			if err == nil && app == "shield" && (op == "profile" || op == "revoke" || op == "enroll" || op == "rotate" || op == "rule" || op == "source") {
				select {
				case shieldChanged <- struct{}{}:
				default:
				}
			}
			return out, err
		})
	}
	register("GET "+root+"file/{token}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, s.serveAppFile(w, r, app) })
}
func (s *server) appGate(r *http.Request, app, action string) (any, error) {
	ctx := r.Context()
	var in appSecurityInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	key := sessionDigest(r)
	if action == "pin" || action == "unlock" {
		var member string
		if err := s.db.QueryRowContext(ctx, "SELECT member FROM sessions WHERE digest=$1 AND expires>now()", key).Scan(&member); err != nil {
			return nil, unauthenticated
		}
		for _, bucket := range []string{key, member} {
			if err := s.limit(ctx, "app/"+app+"/"+action+"/"+bucket, 8); err != nil {
				return nil, err
			}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := s.appSession(ctx, tx, r, app)
	if err != nil {
		return nil, err
	}
	if app == "mind" && (action == "lock" || action == "unlock") {
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE app=$1 AND session_key=$2", mindJournal, key); err != nil {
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
		return done, tx.Commit()
	}
	if !a.Allowed {
		return nil, forbidden
	}
	switch action {
	case "access":
		result := fields{"member": a.ID, "name": a.Name, "owner": a.Role == "owner", "restricted": a.Restricted, "pinEnabled": a.Protected, "locked": a.Locked, "quotaMB": a.Quota, "device": deviceID(a.Session), "expiresAt": a.Until}
		if a.Role == "owner" && !a.Locked && app != mindJournal {
			rows, e := tx.QueryContext(ctx, `SELECT m.id,m.name,coalesce(p.enabled,NOT coalesce(l.restricted,false)),coalesce(p.quota_mb,2048),coalesce(p.revision,0)
    FROM members m LEFT JOIN lifeos_app_policy p ON p.app=$1 AND p.member=m.id
    LEFT JOIN lifeos_access l ON l.member=m.id WHERE m.active AND m.id<>$2 ORDER BY m.name`, app, a.ID)
			if e != nil {
				return nil, e
			}
			defer rows.Close()
			people := []fields{}
			for rows.Next() {
				var id, name string
				var enabled bool
				var mb, v int
				if err = rows.Scan(&id, &name, &enabled, &mb, &v); err != nil {
					return nil, err
				}
				people = append(people, fields{"member": id, "name": name, "enabled": enabled, "quotaMB": effectiveAppQuota(app, mb), "version": v})
			}
			if err = rows.Err(); err != nil {
				return nil, err
			}
			result["members"] = people
		}
		return result, nil
	case "policy":
		if a.Role != "owner" || a.ID == in.Member || a.Locked || app == mindJournal {
			return nil, forbidden
		}
		// The legacy schema requires a positive quota. Keep accepting old
		// clients' policy forms, but no stored value can cap Academy.
		if academyStorage(app) {
			in.Quota = 2048
		}
		if in.Quota < 1 || in.Quota > 1048576 {
			return nil, bad("Check the member storage limit")
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO lifeos_app_policy(app,member,enabled,quota_mb)
    SELECT $1,id,$3,$4 FROM members WHERE active AND id=$2 AND ($5::int=0 OR EXISTS(SELECT FROM lifeos_app_policy WHERE app=$1 AND member=$2))
    ON CONFLICT(app,member) DO UPDATE SET enabled=$3,quota_mb=$4,revision=lifeos_app_policy.revision+1 WHERE lifeos_app_policy.revision=$5`, app, in.Member, in.Enabled, in.Quota, in.Version)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, problem{409, "Reload member access before saving"}
		}
		if err = appRevoke(ctx, tx, app, in.Member); err != nil {
			return nil, err
		}
		if err = householdEvent(ctx, tx, a.ID, app+"-access", in.Member); err != nil {
			return nil, err
		}
		return done, tx.Commit()
	case "pin", "unlock":
		proofApp := app
		material, e := appProof(proofApp, a.ID, "pin", in.PIN)
		if e != nil {
			return nil, e
		}
		if action == "pin" {
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", a.ID).Scan(&hash); err != nil {
				return nil, err
			}
			if !passwordValid(in.Password) || !s.matches(in.Password, hash) {
				return nil, bad("Check your password")
			}
			if err = s.verifyFactor(ctx, tx, a.ID, in.Code); err != nil {
				return nil, err
			}
			if in.PIN != in.Confirmation || in.PIN != "" && (len(in.PIN) < 6 || len(in.PIN) > 12 || strings.Trim(in.PIN, "0123456789") != "") {
				return nil, bad("Enter the same PIN of 6 to 12 digits twice")
			}
			if err = appRevoke(ctx, tx, app, a.ID); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_lock WHERE app=$1 AND member=$2", app, a.ID); err != nil {
				return nil, err
			}
			if in.PIN == "" {
				return done, tx.Commit()
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO lifeos_app_lock(member,app,verifier) VALUES($1,$2,$3)", a.ID, app, s.hash(material, randomID())); err != nil {
				return nil, err
			}
		} else {
			var hash string
			var hits int
			err = tx.QueryRowContext(ctx, "SELECT verifier,failures FROM lifeos_app_lock WHERE member=$1 AND app=$2 FOR UPDATE", a.ID, app).Scan(&hash, &hits)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, missing
			}
			if err != nil {
				return nil, err
			}
			if hits >= 8 {
				return nil, problem{403, "Reset this PIN using your account password"}
			}
			if !s.matches(material, hash) {
				if _, err = tx.ExecContext(ctx, "UPDATE lifeos_app_lock SET failures=failures+1 WHERE app=$1 AND member=$2", app, a.ID); err != nil {
					return nil, err
				}
				if err = tx.Commit(); err != nil {
					return nil, err
				}
				return nil, bad("Check your PIN")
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
		return done, tx.Commit()
	}
	return nil, missing
}

func appRevoke(ctx context.Context, tx *sql.Tx, app, id string) error {
	if app == "music" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM lifeos_podcast_ticket WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", id); err != nil {
			return err
		}
	}
	if app == "mind" {
		if err := appRevoke(ctx, tx, mindJournal, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM lifeos_file_ticket WHERE app=$1 AND session_key IN (SELECT digest FROM sessions WHERE member=$2)", app, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE app=$1 AND member=$2", app, id)
	return err
}
