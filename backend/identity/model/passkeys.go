package model

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
)

const PasskeySchema = `
CREATE TABLE IF NOT EXISTS lifeos_passkey (
  id text PRIMARY KEY,
  member text NOT NULL REFERENCES members(id),
  rp_id text NOT NULL,
  name text NOT NULL,
  credential_id bytea NOT NULL UNIQUE,
  credential jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  last_used_at timestamptz
);
CREATE INDEX IF NOT EXISTS passkey_member ON lifeos_passkey(member,rp_id);
CREATE TABLE IF NOT EXISTS lifeos_passkey_challenge (
  key_hash text PRIMARY KEY,
  purpose text NOT NULL CHECK(purpose IN ('login','register','factor')),
  rp_id text NOT NULL,
  origin text NOT NULL,
  member text REFERENCES members(id),
  session_key text REFERENCES sessions(digest) ON DELETE CASCADE,
  passkey text REFERENCES lifeos_passkey(id) ON DELETE CASCADE,
  name text NOT NULL DEFAULT '',
  session_data jsonb,
  attempts int NOT NULL DEFAULT 0,
  expires timestamptz NOT NULL DEFAULT clock_timestamp()+interval '2 minutes',
  CHECK((purpose='register')=(session_key IS NOT NULL)),
  CHECK((purpose='factor')=(passkey IS NOT NULL)),
  CHECK((purpose='login')=(member IS NULL))
);
CREATE INDEX IF NOT EXISTS passkey_expiry ON lifeos_passkey_challenge(expires);
CREATE OR REPLACE FUNCTION revoke_member_passkeys() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  -- Do not reactivate former authenticators if the same email is invited
  -- again under its previous financial identity.
  DELETE FROM lifeos_passkey_challenge WHERE member=NEW.id;
  IF NOT NEW.active THEN
    DELETE FROM lifeos_passkey WHERE member=NEW.id;
  END IF;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER passkey_member_state AFTER UPDATE OF active,hash ON members
  FOR EACH ROW WHEN (OLD.active IS DISTINCT FROM NEW.active OR OLD.hash IS DISTINCT FROM NEW.hash)
  EXECUTE FUNCTION revoke_member_passkeys();
`

const PasskeyPath = "/api/v1/security/passkeys"

var passkeyInvalid = platform.Problem{Code: 401, Text: "Passkey verification failed or expired. Start again"}

type passkeyUser struct {
	platform.Member
	keys []wa.Credential
}

func (u passkeyUser) WebAuthnID() []byte {
	handle := sha256.Sum256([]byte("lifeos-passkey\x00" + u.ID))
	return handle[:]
}

func (u passkeyUser) WebAuthnName() string { return u.Email }

func (u passkeyUser) WebAuthnDisplayName() string { return u.Name }

func (u passkeyUser) WebAuthnCredentials() []wa.Credential { return u.keys }

type passkeyInput struct {
	ID         string          `json:"id"`
	RequestID  string          `json:"requestId"`
	Name       string          `json:"name"`
	Password   string          `json:"currentPassword"`
	Code       string          `json:"code"`
	Credential json.RawMessage `json:"credential"`
}

type passkeyDescription struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

func PasskeyRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	register("GET /.well-known/assetlinks.json", platform.BindEndpoint(s, PasskeyAssetLinks))
	register("GET "+PasskeyPath, platform.BindEndpoint(s, passkeyRequest))
	for _, action := range []string{"register/start", "register/finish", "remove", "login/start", "login/finish", "login/factor"} {
		register("POST "+PasskeyPath+"/"+action, platform.BindEndpoint(s, passkeyRequest))
	}
}

func passkeyRequest(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	action := strings.TrimPrefix(r.URL.Path, PasskeyPath+"/")
	rp := PasskeyProvider(s, r)
	write := r.Method == http.MethodPost
	login := strings.HasPrefix(action, "login/")
	session := platform.SessionDigest(r)
	var input passkeyInput
	if write {
		if rp.Reason != "" && action != "remove" {
			return nil, platform.Problem{Code: 503, Text: rp.Reason}
		}
		if login {
			session = ""
			if err := s.Limit(ctx, "passkey:"+Peer(s, r), 36); err != nil {
				return nil, err
			}
		} else if err := s.Limit(ctx, "security:"+session, 24); err != nil {
			return nil, err
		}
		if err := platform.Decode(r, &input); err != nil {
			return nil, err
		}
	}
	// Consume the ceremony in a separate atomic statement. Invalid assertions
	// and later transaction rollbacks cannot revive a used challenge.
	var challenge passkeyChallenge
	if action == "register/finish" || action == "login/finish" {
		purpose, _, _ := strings.Cut(action, "/")
		var err error
		challenge, err = takePasskeyChallenge(s, ctx, rp, input.RequestID, purpose, session)
		if err != nil {
			return nil, err
		}
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if write && action != "login/start" {
		if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
			return nil, err
		}
	}
	if login {
		switch action {
		case "login/start":
			options, data, e := rp.Web.BeginDiscoverableLogin(wa.WithUserVerification(protocol.VerificationRequired))
			if e != nil {
				return nil, e
			}
			return startPasskeyChallenge(ctx, tx, rp, "login", "", "", "", options.Response, data)
		case "login/finish":
			return finishPasskeyLogin(s, w, r, tx, rp, challenge, input)
		case "login/factor":
			return completePasskeyFactor(s, w, r, tx, rp, input)
		}
	}
	me, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if action == "remove" || action == "register/start" {
		var hash string
		if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
			return nil, err
		}
		if !platform.PasswordValid(input.Password) || !s.Matches(input.Password, hash) {
			return nil, platform.Bad("Check the current password")
		}
		if err = VerifyFactor(s, ctx, tx, me.ID, input.Code); err != nil {
			return nil, err
		}
	}
	switch action {
	case "remove":
		res, e := tx.ExecContext(ctx, "DELETE FROM lifeos_passkey WHERE member=$1 AND id=$2", me.ID, input.ID)
		if e != nil {
			return nil, e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, platform.Missing
		}
		if err = platform.SecurityAudit(ctx, tx, me.ID, "passkey-removed", session); err != nil {
			return nil, err
		}
	case "register/start", "register/finish":
		user, e := loadPasskeyUser(ctx, tx, me, rp.id)
		if e != nil {
			return nil, e
		}
		if len(user.keys) >= 10 {
			return nil, platform.Bad("Remove a passkey before adding another")
		}
		if action == "register/start" {
			name := strings.TrimSpace(input.Name)
			if name == "" || !finance.ValidLabel(name, 80) {
				return nil, platform.Bad("Enter a passkey name of up to 80 characters")
			}
			excluded := make([]protocol.CredentialDescriptor, 0, len(user.keys))
			for _, key := range user.keys {
				excluded = append(excluded, key.Descriptor())
			}
			options, data, e := rp.Web.BeginRegistration(user, wa.WithExclusions(excluded))
			if e != nil {
				return nil, e
			}
			return startPasskeyChallenge(ctx, tx, rp, "register", me.ID, session, name, options.Response, data)
		}
		if challenge.member != me.ID {
			return nil, passkeyInvalid
		}
		parsed, e := protocol.ParseCredentialCreationResponseBytes(input.Credential)
		if e != nil || parsed.Response.CollectedClientData.Origin != rp.Origin {
			return nil, passkeyInvalid
		}
		key, e := rp.Web.CreateCredential(user, challenge.data, parsed)
		if e != nil || !key.Flags.UserVerified {
			return nil, passkeyInvalid
		}
		raw, e := json.Marshal(key)
		if e != nil {
			return nil, e
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_passkey(id,member,rp_id,name,credential_id,credential)
			VALUES($1,$2,$3,$4,$5,$6)`, platform.RandomID(), me.ID, rp.id, challenge.name, key.ID, raw); err != nil {
			return nil, err
		}
		if err = platform.SecurityAudit(ctx, tx, me.ID, "passkey-added", session); err != nil {
			return nil, err
		}
	}
	return passkeyList(ctx, tx, rp, me.ID)
}

func passkeyList(ctx context.Context, tx *sql.Tx, rp passkeyRP, id string) (any, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,name,created_at,last_used_at FROM lifeos_passkey WHERE member=$1 ORDER BY created_at,id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []passkeyDescription{}
	for rows.Next() {
		var key passkeyDescription
		if err = rows.Scan(&key.ID, &key.Name, &key.CreatedAt, &key.LastUsedAt); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"enabled": rp.Web != nil, "rpId": rp.id, "reason": rp.Reason, "passkeys": keys}, tx.Commit()
}

func loadPasskeyUser(ctx context.Context, tx *sql.Tx, me platform.Member, rpid string) (passkeyUser, error) {
	u := passkeyUser{Member: me}
	rows, err := tx.QueryContext(ctx, "SELECT credential FROM lifeos_passkey WHERE member=$1 AND rp_id=$2", me.ID, rpid)
	if err != nil {
		return u, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var credential wa.Credential
		if err = rows.Scan(&raw); err != nil {
			return u, err
		}
		if err = json.Unmarshal(raw, &credential); err != nil {
			return u, err
		}
		u.keys = append(u.keys, credential)
	}
	return u, rows.Err()
}

type passkeyChallenge struct {
	member, name string
	data         wa.SessionData
}

func startPasskeyChallenge(ctx context.Context, tx *sql.Tx, rp passkeyRP, purpose, person, session, name string, options any, data *wa.SessionData) (any, error) {
	requestID := platform.RandomID()
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_passkey_challenge WHERE expires<=clock_timestamp()"); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_passkey_challenge(key_hash,purpose,rp_id,origin,member,session_key,name,session_data)
		VALUES($1,$2,$3,$4,nullif($5,''),nullif($6,''),$7,$8)`, platform.Digest(requestID), purpose, rp.id, rp.Origin, person, session, name, raw); err != nil {
		return nil, err
	}
	return map[string]any{"requestId": requestID, "publicKey": options}, tx.Commit()
}

func takePasskeyChallenge(s *platform.Server, ctx context.Context, rp passkeyRP, id, purpose, session string) (passkeyChallenge, error) {
	var c passkeyChallenge
	var raw []byte
	err := s.Db.QueryRowContext(ctx, `DELETE FROM lifeos_passkey_challenge
		WHERE key_hash=$1 AND purpose=$2 AND session_key IS NOT DISTINCT FROM nullif($3,'')
		AND origin=$4 AND rp_id=$5 AND expires>clock_timestamp()
		RETURNING coalesce(member,''),name,session_data`, platform.Digest(id), purpose, session, rp.Origin, rp.id).Scan(&c.member, &c.name, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, passkeyInvalid
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(raw, &c.data); err != nil {
		return c, err
	}
	if c.data.UserVerification != protocol.VerificationRequired || c.data.RelyingPartyID != rp.id {
		return c, passkeyInvalid
	}
	return c, nil
}
