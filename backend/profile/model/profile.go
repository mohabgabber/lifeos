package model

import (
	"context"
	"database/sql"
	"errors"
	"lifeos/backend/internal/platform"
	"strings"
	"time"
)

const ProfileSchema = `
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

type ProfileChange struct {
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expiresAt"`
	Delivery  string    `json:"delivery"`
}

type ProfileInfo struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Email         string         `json:"email"`
	HasAvatar     bool           `json:"hasAvatar"`
	AvatarVersion int            `json:"avatarVersion"`
	Pending       *ProfileChange `json:"pending,omitempty"`
}

type ProfileInput struct {
	Email    string `json:"email"`
	Token    string `json:"token"`
	Password string `json:"currentPassword"`
	Code     string `json:"code"`
	Image    string `json:"image"`
	Remove   bool   `json:"remove"`
}

const ProfileRoot = "/api/v1/profile"

func profileEmailAvailable(ctx context.Context, tx *sql.Tx, email string) error {
	var unavailable bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM members WHERE email=$1)
		OR EXISTS(SELECT FROM links WHERE kind='invite' AND email=$1 AND expires>clock_timestamp())`, email).Scan(&unavailable)
	if err != nil {
		return err
	}
	if unavailable {
		return platform.Problem{Code: 409, Text: "This address is unavailable. Choose another address"}
	}
	return nil
}

func StartProfileEmail(s *platform.Server, ctx context.Context, tx *sql.Tx, me platform.Member, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if !platform.CleanEmail(email) || email == me.Email {
		return platform.Bad("Enter a different valid email address")
	}
	if !platform.MailReady() && s.Deliver == nil {
		return platform.Problem{Code: 503, Text: "Email delivery is not configured"}
	}
	if err := profileEmailAvailable(ctx, tx, email); err != nil {
		return err
	}
	token := platform.RandomID()
	var expires time.Time
	err := tx.QueryRowContext(ctx, `INSERT INTO lifeos_email_change(member,prior_email,new_email,token_hash,expires)
		VALUES($1,$2,$3,$4,clock_timestamp()+interval '30 minutes')
		ON CONFLICT(member) DO UPDATE SET prior_email=excluded.prior_email,new_email=excluded.new_email,
		token_hash=excluded.token_hash,expires=excluded.expires,delivery='queued' RETURNING expires`,
		me.ID, me.Email, email, platform.Digest(token)).Scan(&expires)
	if err != nil {
		return err
	}
	return enqueueProfileMail(ctx, tx, "verify", platform.Digest(token), expires, ProfileMail{email, "Verify your new LifeOS email address", s.Origin + "/#verify-email=" + token})
}

func ConfirmProfileEmail(s *platform.Server, ctx context.Context, tx *sql.Tx, token string) error {
	var id, previous, email string
	err := tx.QueryRowContext(ctx, `DELETE FROM lifeos_email_change c USING members m
		WHERE m.id=c.member AND m.active AND m.email=c.prior_email AND c.token_hash=$1
		AND c.expires>clock_timestamp() RETURNING c.member,c.prior_email,c.new_email`, platform.Digest(token)).Scan(&id, &previous, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.Bad("The email verification link has expired or was already used")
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
	if err = platform.SecurityAudit(ctx, tx, id, "email-changed", ""); err != nil {
		return err
	}
	return enqueueProfileMail(ctx, tx, "notice", platform.Digest(token), time.Now().Add(24*time.Hour),
		ProfileMail{previous, "Your LifeOS sign-in email has changed", "All sessions were signed out. Contact your household administrator immediately if you did not request this change.\r\n" + s.Origin})
}
