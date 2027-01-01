package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

const profileSchema = `
CREATE TABLE IF NOT EXISTS lifeos_avatar (
  member text PRIMARY KEY REFERENCES members(id),
  version int NOT NULL DEFAULT 1,
  data bytea CHECK(octet_length(data)<=2097152)
);
CREATE TABLE IF NOT EXISTS lifeos_email_change (
  member text PRIMARY KEY REFERENCES members(id),
  prior_email text NOT NULL,
  new_email text NOT NULL,
  token_hash text NOT NULL UNIQUE,
  expires timestamptz NOT NULL,
  delivery text NOT NULL DEFAULT 'queued' CHECK(delivery IN ('queued','sent','failed'))
);
CREATE INDEX IF NOT EXISTS email_change_expiry ON lifeos_email_change(expires);
CREATE TABLE IF NOT EXISTS lifeos_mail_outbox (
  id text PRIMARY KEY,
  kind text NOT NULL CHECK(kind IN ('invite','verify','notice')),
  link_hash text NOT NULL,
  encrypted bytea NOT NULL,
  expires timestamptz NOT NULL,
  attempts int NOT NULL DEFAULT 0,
  next_attempt timestamptz NOT NULL DEFAULT now(),
  lease text,
  lease_until timestamptz,
  UNIQUE(kind,link_hash)
);
CREATE INDEX IF NOT EXISTS pending_mail ON lifeos_mail_outbox(next_attempt);
CREATE OR REPLACE FUNCTION cancel_superseded_invitation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  DELETE FROM lifeos_mail_outbox WHERE kind='invite' AND link_hash=OLD.digest;
  RETURN OLD;
END $$;
CREATE OR REPLACE TRIGGER cancel_invitation_mail AFTER DELETE OR UPDATE OF digest ON links
  FOR EACH ROW WHEN (OLD.kind='invite') EXECUTE FUNCTION cancel_superseded_invitation();
CREATE OR REPLACE FUNCTION cancel_email_verification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  DELETE FROM lifeos_mail_outbox WHERE kind='verify' AND link_hash=OLD.token_hash;
  RETURN OLD;
END $$;
CREATE OR REPLACE TRIGGER cancel_verification_mail AFTER DELETE OR UPDATE OF token_hash ON lifeos_email_change
  FOR EACH ROW EXECUTE FUNCTION cancel_email_verification();
CREATE OR REPLACE FUNCTION cancel_pending_email_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  DELETE FROM lifeos_email_change WHERE member=NEW.id;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER cancel_profile_verification AFTER UPDATE OF active,hash,email ON members
  FOR EACH ROW WHEN (OLD.active IS DISTINCT FROM NEW.active OR OLD.hash IS DISTINCT FROM NEW.hash OR OLD.email IS DISTINCT FROM NEW.email)
  EXECUTE FUNCTION cancel_pending_email_change();
`

type profileChange struct {
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expiresAt"`
	Delivery  string    `json:"delivery"`
}

type profileInfo struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Email         string         `json:"email"`
	HasAvatar     bool           `json:"hasAvatar"`
	AvatarVersion int            `json:"avatarVersion"`
	Pending       *profileChange `json:"pending,omitempty"`
}

type profileInput struct {
	Email    string `json:"email"`
	Token    string `json:"token"`
	Password string `json:"currentPassword"`
	Code     string `json:"code"`
	Image    string `json:"image"`
	Remove   bool   `json:"remove"`
}

const profileRoot = "/api/v1/profile"

func (s *server) profileRoutes(register func(string, endpoint)) {
	register("GET "+profileRoot, s.profileRequest)
	register("GET "+profileRoot+"/avatar", s.profileRequest)
	for _, path := range []string{"avatar", "email/start", "email/cancel", "email/confirm"} {
		register("POST "+profileRoot+"/"+path, s.profileRequest)
	}
}

func (s *server) profileRequest(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	write := r.Method == http.MethodPost
	action := strings.TrimPrefix(r.URL.Path, profileRoot+"/")
	session := sessionDigest(r)
	var input profileInput
	if write {
		bucket := "security:" + session
		if action == "email/confirm" {
			bucket = "email-change:" + s.peer(r)
		}
		if err := s.limit(ctx, bucket, 24); err != nil {
			return nil, err
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if write {
		if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
			return nil, err
		}
	}
	if action == "email/confirm" {
		if err = s.confirmProfileEmail(ctx, tx, strings.TrimSpace(input.Token)); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return done, nil
	}
	me, err := sessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if !write && action == "avatar" {
		var data []byte
		if err = tx.QueryRowContext(ctx, `SELECT data FROM lifeos_avatar WHERE member=$1 AND data IS NOT NULL`, me.ID).Scan(&data); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		_, err = w.Write(data)
		return nil, err
	}
	if write {
		var hash string
		if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
			return nil, err
		}
		if !passwordValid(input.Password) || !s.matches(input.Password, hash) {
			return nil, bad("Check the current password")
		}
		if err = s.verifyFactor(ctx, tx, me.ID, input.Code); err != nil {
			return nil, err
		}
		switch action {
		case "avatar":
			if (input.Image != "") == input.Remove {
				return nil, bad("Choose a profile image or remove the existing image")
			}
			var jpeg []byte
			if !input.Remove {
				if jpeg, err = profileAvatar(input.Image); err != nil {
					return nil, err
				}
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_avatar(member,data) VALUES($1,$2)
				ON CONFLICT(member) DO UPDATE SET data=excluded.data,version=lifeos_avatar.version+1`, me.ID, jpeg)
		case "email/start":
			err = s.startProfileEmail(ctx, tx, me, input.Email)
		case "email/cancel":
			_, err = tx.ExecContext(ctx, "DELETE FROM lifeos_email_change WHERE member=$1", me.ID)
		default:
			return nil, missing
		}
		if err != nil {
			return nil, err
		}
		if err = securityAudit(ctx, tx, me.ID, action, session); err != nil {
			return nil, err
		}
	}
	result := profileInfo{ID: me.ID, Name: me.Name, Email: me.Email}
	if err = tx.QueryRowContext(ctx, `SELECT data IS NOT NULL,version FROM lifeos_avatar WHERE member=$1`, me.ID).
		Scan(&result.HasAvatar, &result.AvatarVersion); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var change profileChange
	err = tx.QueryRowContext(ctx, `SELECT new_email,expires,delivery FROM lifeos_email_change
		WHERE member=$1 AND expires>clock_timestamp()`, me.ID).Scan(&change.Email, &change.ExpiresAt, &change.Delivery)
	if err == nil {
		result.Pending = &change
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return result, tx.Commit()
}

func profileEmailAvailable(ctx context.Context, tx *sql.Tx, email string) error {
	var unavailable bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM members WHERE email=$1)
		OR EXISTS(SELECT FROM links WHERE kind='invite' AND email=$1 AND expires>clock_timestamp())`, email).Scan(&unavailable)
	if err != nil {
		return err
	}
	if unavailable {
		return problem{409, "This address is unavailable. Choose another address"}
	}
	return nil
}

func (s *server) startProfileEmail(ctx context.Context, tx *sql.Tx, me member, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if !cleanEmail(email) || email == me.Email {
		return bad("Enter a different valid email address")
	}
	if !mailReady() && s.deliver == nil {
		return problem{503, "Email delivery is not configured"}
	}
	if err := profileEmailAvailable(ctx, tx, email); err != nil {
		return err
	}
	token := randomID()
	var expires time.Time
	err := tx.QueryRowContext(ctx, `INSERT INTO lifeos_email_change(member,prior_email,new_email,token_hash,expires)
		VALUES($1,$2,$3,$4,clock_timestamp()+interval '30 minutes')
		ON CONFLICT(member) DO UPDATE SET prior_email=excluded.prior_email,new_email=excluded.new_email,
		token_hash=excluded.token_hash,expires=excluded.expires,delivery='queued' RETURNING expires`,
		me.ID, me.Email, email, digest(token)).Scan(&expires)
	if err != nil {
		return err
	}
	return enqueueProfileMail(ctx, tx, "verify", digest(token), expires, profileMail{email, "Verify your new LifeOS email address", s.origin + "/#verify-email=" + token})
}

func (s *server) confirmProfileEmail(ctx context.Context, tx *sql.Tx, token string) error {
	var id, previous, email string
	err := tx.QueryRowContext(ctx, `DELETE FROM lifeos_email_change c USING members m
		WHERE m.id=c.member AND m.active AND m.email=c.prior_email AND c.token_hash=$1
		AND c.expires>clock_timestamp() RETURNING c.member,c.prior_email,c.new_email`, digest(token)).Scan(&id, &previous, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return bad("The email verification link has expired or was already used")
	}
	if err != nil {
		return err
	}
	if err = profileEmailAvailable(ctx, tx, email); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE members SET email=$1 WHERE id=$2", email, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE kind='reset' AND email IN ($1,$2)", previous, email); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1", id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_passkey_challenge WHERE member=$1", id); err != nil {
		return err
	}
	if err = securityAudit(ctx, tx, id, "email-changed", ""); err != nil {
		return err
	}
	return enqueueProfileMail(ctx, tx, "notice", digest(token), time.Now().Add(24*time.Hour),
		profileMail{previous, "Your LifeOS sign-in email has changed", "All sessions were signed out. Contact your household administrator immediately if you did not request this change.\r\n" + s.origin})
}
