package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

const securitySchema = `
CREATE TABLE IF NOT EXISTS lifeos_device(
 session_key text PRIMARY KEY REFERENCES sessions(digest) ON DELETE CASCADE,
 label text NOT NULL,created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS lifeos_app_lock(
 member text NOT NULL REFERENCES members(id),app text NOT NULL,
 verifier text NOT NULL,failures int NOT NULL DEFAULT 0,PRIMARY KEY(member,app)
);
CREATE TABLE IF NOT EXISTS lifeos_app_grant(
 session_key text REFERENCES sessions(digest) ON DELETE CASCADE,
 member text NOT NULL,app text NOT NULL,expires timestamptz NOT NULL,
 PRIMARY KEY(session_key,app),FOREIGN KEY(member,app) REFERENCES lifeos_app_lock ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS lifeos_authenticator(
 member text PRIMARY KEY REFERENCES members(id), encrypted bytea NOT NULL,
 active boolean NOT NULL DEFAULT false, pending_session text,
 started timestamptz NOT NULL DEFAULT now(),last_step bigint NOT NULL DEFAULT -1
);
CREATE TABLE IF NOT EXISTS lifeos_recovery(
 member text REFERENCES lifeos_authenticator(member) ON DELETE CASCADE,
 hash text NOT NULL,PRIMARY KEY(member,hash)
);
CREATE TABLE IF NOT EXISTS lifeos_security_event(
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 member text NOT NULL REFERENCES members(id),action text NOT NULL,
 at_time timestamptz NOT NULL DEFAULT clock_timestamp(),device text NOT NULL
);
CREATE OR REPLACE TRIGGER security_event_guard BEFORE UPDATE OR DELETE ON lifeos_security_event
 FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
`

var financeLocked = problem{423, "Finance is locked"}

type lockStatus struct {
	Enabled       bool   `json:"pinEnabled"`
	Locked        bool   `json:"locked"`
	NeedsPassword bool   `json:"needsPassword"`
	ExpiresAt     string `json:"expiresAt,omitempty"`
}

func financeLock(ctx context.Context, tx *sql.Tx, memberID, session string) (lockStatus, error) {
	var status lockStatus
	var expires sql.NullTime
	err := tx.QueryRowContext(ctx, `SELECT l.failures>=5,g.expires FROM lifeos_app_lock l
 LEFT JOIN lifeos_app_grant g ON g.member=l.member AND g.app=l.app AND g.session_key=$2 AND g.expires>clock_timestamp()
 WHERE l.member=$1 AND l.app='finance' FOR SHARE OF l`, memberID, session).Scan(&status.NeedsPassword, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	status.Enabled = true
	status.Locked = !expires.Valid
	if expires.Valid {
		status.ExpiresAt = expires.Time.UTC().Format(time.RFC3339Nano)
	}
	return status, nil
}

func registerDevice(ctx context.Context, tx *sql.Tx, r *http.Request, id, key string) error {
	label := "Web browser"
	if nativeClient(r) {
		label = clientChannel(r)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO lifeos_device(session_key,label) VALUES($1,$2)", key, label); err != nil {
		return err
	}
	return securityAudit(ctx, tx, id, "sign-in", key)
}

func deviceID(key string) string { return digest("lifeos-device\x00" + key) }
func securityAudit(ctx context.Context, tx *sql.Tx, id, action, key string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO lifeos_security_event(member,action,device) VALUES($1,$2,$3)`, id, action, deviceID(key))
	return err
}

func (s *server) securityRoutes(register func(string, endpoint)) {
	register("POST /api/v1/privacy/{operation}", s.privacyData)
	register("GET /api/v1/settings", s.accountSettings)
	register("GET /api/v1/settings/server", s.serviceStatus)
	register("POST /api/v1/settings/server/storage", s.setStorageLimit)
	register("GET /api/v1/security", s.security)
	for _, action := range []string{"lock", "unlock", "pin", "revoke", "totp/start", "totp/confirm", "totp/disable"} {
		register("POST /api/v1/security/"+action, s.security)
	}
}

type securityInput struct {
	ID           string `json:"id"`
	Password     string `json:"currentPassword"`
	PIN          string `json:"pin"`
	Confirmation string `json:"confirmation"`
	Code         string `json:"code"`
}

func securityInfo(ctx context.Context, tx *sql.Tx, me member, key string) (any, error) {
	status, err := financeLock(ctx, tx, me.ID, key)
	if err != nil {
		return nil, err
	}
	var enabled bool
	var remaining int
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM lifeos_authenticator WHERE member=$1 AND active),
 (SELECT count(*) FROM lifeos_recovery WHERE member=$1)`, me.ID).Scan(&enabled, &remaining)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.digest,s.expires,coalesce(nullif(d.nickname,''),nullif(d.client,''),d.label,'Existing session'),d.created_at,coalesce(nullif(d.client,''),d.label,''),d.last_seen FROM sessions s
 LEFT JOIN lifeos_device d ON s.digest=d.session_key WHERE s.member=$1 AND s.expires>now() ORDER BY (s.digest=$2) DESC,s.expires DESC`, me.ID, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := []map[string]any{}
	for rows.Next() {
		var token, label string
		var expires time.Time
		var created, last sql.NullTime
		var platform string
		if err = rows.Scan(&token, &expires, &label, &created, &platform, &last); err != nil {
			return nil, err
		}
		item := map[string]any{"id": deviceID(token), "label": label, "current": token == key, "expiresAt": expires.UTC()}
		if created.Valid {
			item["createdAt"] = created.Time.UTC()
		}
		item["platform"] = platform
		if last.Valid {
			item["lastSeen"] = last.Time.UTC()
		}
		devices = append(devices, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	history, err := tx.QueryContext(ctx, `SELECT action,at_time,device FROM lifeos_security_event WHERE member=$1 ORDER BY seq DESC LIMIT 30`, me.ID)
	if err != nil {
		return nil, err
	}
	defer history.Close()
	events := []map[string]any{}
	for history.Next() {
		var action, device string
		var at time.Time
		if err = history.Scan(&action, &at, &device); err != nil {
			return nil, err
		}
		events = append(events, map[string]any{"action": action, "at": at.UTC(), "device": device})
	}
	result := map[string]any{"me": me, "app": "finance", "sessions": devices, "pinEnabled": status.Enabled, "locked": status.Locked,
		"needsPassword": status.NeedsPassword, "totpEnabled": enabled, "recoveryRemaining": remaining, "history": events}
	if status.ExpiresAt != "" {
		result["expiresAt"] = status.ExpiresAt
	}
	return result, history.Err()
}

func (s *server) security(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	key := sessionDigest(r)
	action := strings.TrimPrefix(r.URL.Path, "/api/v1/security/")
	write := r.Method == http.MethodPost
	var input securityInput
	if write {
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		if action != "lock" {
			if err := s.limit(ctx, "security:"+key, 24); err != nil {
				return nil, err
			}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if write {
		// Take locks in the same order as household and session management.
		if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
			return nil, err
		}
	}
	me, err := sessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if !write {
		return securityInfo(ctx, tx, me, key)
	}
	if action == "lock" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE session_key=$1 AND app='finance'", key); err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	result := any(done)
	if action != "unlock" || input.Password != "" {
		var hash string
		if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
			return nil, err
		}
		if !passwordValid(input.Password) || !s.matches(input.Password, hash) {
			return nil, bad("Check the current password")
		}
		if action != "totp/confirm" && action != "unlock" {
			if err = s.verifyFactor(ctx, tx, me.ID, input.Code); err != nil {
				return nil, err
			}
		}
	}
	switch action {
	case "pin", "unlock":
		if err = s.changeFinanceLock(ctx, tx, me.ID, key, action, input); err != nil {
			return nil, err
		}
	case "revoke":
		if input.ID == "all" {
			_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1", me.ID)
		} else {
			var victim string
			rows, e := tx.QueryContext(ctx, "SELECT digest FROM sessions WHERE member=$1 AND digest<>$2", me.ID, key)
			if e != nil {
				return nil, e
			}
			for rows.Next() {
				var candidate string
				if e = rows.Scan(&candidate); e != nil {
					rows.Close()
					return nil, e
				}
				if deviceID(candidate) == input.ID {
					victim = candidate
				}
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return nil, e
			}
			if victim == "" {
				return nil, missing
			}
			_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE digest=$1 AND member=$2", victim, me.ID)
		}
	case "totp/start", "totp/confirm", "totp/disable":
		result, err = s.changeAuthenticator(ctx, tx, me, key, action, input.Code)
	default:
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	if err = securityAudit(ctx, tx, me.ID, action, key); err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

func (s *server) changeFinanceLock(ctx context.Context, tx *sql.Tx, id, key, action string, in securityInput) error {
	if action == "pin" {
		if in.PIN != in.Confirmation {
			return bad("Enter the same PIN twice")
		}
		if in.PIN == "" {
			_, err := tx.ExecContext(ctx, "DELETE FROM lifeos_app_lock WHERE member=$1 AND app='finance'", id)
			return err
		}
		if len(in.PIN) < 6 || len(in.PIN) > 12 || strings.Trim(in.PIN, "0123456789") != "" {
			return bad("Use 6 to 12 digits")
		}
		verifier, err := s.pinMaterial(id, in.PIN)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_app_lock(member,app,verifier) VALUES($1,'finance',$2)
   ON CONFLICT(member,app) DO UPDATE SET verifier=excluded.verifier,failures=0`, id, s.hash(verifier, randomID())); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM lifeos_app_grant WHERE member=$1 AND app='finance'`, id); err != nil {
			return err
		}
	} else {
		var verifier string
		var failures int
		if err := tx.QueryRowContext(ctx, "SELECT verifier,failures FROM lifeos_app_lock WHERE member=$1 AND app='finance' FOR UPDATE", id).Scan(&verifier, &failures); err != nil {
			return err
		}
		if in.Password == "" {
			if failures >= 5 {
				return problem{428, "Enter your current password to unlock Finance"}
			}
			material, err := s.pinMaterial(id, in.PIN)
			if err != nil {
				return err
			}
			if !s.matches(material, verifier) {
				if _, err = tx.ExecContext(ctx, `UPDATE lifeos_app_lock SET failures=failures+1 WHERE member=$1 AND app='finance'`, id); err != nil {
					return err
				}
				if err = securityAudit(ctx, tx, id, "unlock-failed", key); err != nil {
					return err
				}
				if err = tx.Commit(); err != nil {
					return err
				}
				if failures >= 4 {
					return problem{428, "Enter your current password to unlock Finance"}
				}
				return bad("Check the Finance PIN")
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lifeos_app_lock SET failures=0 WHERE member=$1 AND app='finance'", id); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO lifeos_app_grant(session_key,member,app,expires) VALUES($1,$2,'finance',clock_timestamp()+interval '15 minutes')
  ON CONFLICT(session_key,app) DO UPDATE SET expires=excluded.expires`, key, id)
	return err
}
