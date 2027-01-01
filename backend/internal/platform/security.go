package platform

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

const SecuritySchema = `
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

var FinanceLocked = Problem{423, "Finance is locked"}

type LockStatus struct {
	Enabled       bool   `json:"pinEnabled"`
	Locked        bool   `json:"locked"`
	NeedsPassword bool   `json:"needsPassword"`
	ExpiresAt     string `json:"expiresAt,omitempty"`
}

func FinanceLock(ctx context.Context, tx *sql.Tx, memberID, session string) (LockStatus, error) {
	var status LockStatus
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

func RegisterDevice(ctx context.Context, tx *sql.Tx, r *http.Request, id, key string) error {
	label := "Web browser"
	if NativeClient(r) {
		label = ClientChannel(r)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO lifeos_device(session_key,label) VALUES($1,$2)", key, label); err != nil {
		return err
	}
	return SecurityAudit(ctx, tx, id, "sign-in", key)
}

func DeviceID(key string) string { return Digest("lifeos-device\x00" + key) }

func SecurityAudit(ctx context.Context, tx *sql.Tx, id, action, key string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO lifeos_security_event(member,action,device) VALUES($1,$2,$3)`, id, action, DeviceID(key))
	return err
}

type SecurityInput struct {
	ID           string `json:"id"`
	Password     string `json:"currentPassword"`
	PIN          string `json:"pin"`
	Confirmation string `json:"confirmation"`
	Code         string `json:"code"`
}

func SecurityInfo(ctx context.Context, tx *sql.Tx, me Member, key string) (any, error) {
	status, err := FinanceLock(ctx, tx, me.ID, key)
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
		item := map[string]any{"id": DeviceID(token), "label": label, "current": token == key, "expiresAt": expires.UTC()}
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

func (s *Server) ChangeFinanceLock(ctx context.Context, tx *sql.Tx, id, key, action string, in SecurityInput) error {
	if action == "pin" {
		if in.PIN != in.Confirmation {
			return Bad("Enter the same PIN twice")
		}
		if in.PIN == "" {
			_, err := tx.ExecContext(ctx, "DELETE FROM lifeos_app_lock WHERE member=$1 AND app='finance'", id)
			return err
		}
		if len(in.PIN) < 6 || len(in.PIN) > 12 || strings.Trim(in.PIN, "0123456789") != "" {
			return Bad("Use 6 to 12 digits")
		}
		verifier, err := s.pinMaterial(id, in.PIN)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_app_lock(member,app,verifier) VALUES($1,'finance',$2)
   ON CONFLICT(member,app) DO UPDATE SET verifier=excluded.verifier,failures=0`, id, s.Hash(verifier, RandomID())); err != nil {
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
				return Problem{428, "Enter your current password to unlock Finance"}
			}
			material, err := s.pinMaterial(id, in.PIN)
			if err != nil {
				return err
			}
			if !s.Matches(material, verifier) {
				if _, err = tx.ExecContext(ctx, `UPDATE lifeos_app_lock SET failures=failures+1 WHERE member=$1 AND app='finance'`, id); err != nil {
					return err
				}
				if err = SecurityAudit(ctx, tx, id, "unlock-failed", key); err != nil {
					return err
				}
				if err = tx.Commit(); err != nil {
					return err
				}
				if failures >= 4 {
					return Problem{428, "Enter your current password to unlock Finance"}
				}
				return Bad("Check the Finance PIN")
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
