package model

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
	"lifeos/backend/internal/platform"
	"net/http"
)

func finishPasskeyLogin(s *platform.Server, w http.ResponseWriter, r *http.Request, tx *sql.Tx, rp passkeyRP, challenge passkeyChallenge, input passkeyInput) (any, error) {
	ctx := r.Context()
	parsed, err := protocol.ParseCredentialRequestResponseBytes(input.Credential)
	if err != nil || parsed.Response.CollectedClientData.Origin != rp.Origin {
		return nil, passkeyInvalid
	}
	var user passkeyUser
	var id string
	lookup := func(rawID, handle []byte) (wa.User, error) {
		var raw []byte
		e := tx.QueryRowContext(ctx, `SELECT p.id,p.credential,m.id,m.name,m.email FROM lifeos_passkey p
			JOIN members m ON p.member=m.id AND m.active
			WHERE p.rp_id=$1 AND p.credential_id=$2 FOR UPDATE OF p FOR SHARE OF m`, rp.id, rawID).
			Scan(&id, &raw, &user.ID, &user.Name, &user.Email)
		if e != nil {
			return nil, e
		}
		if !bytes.Equal(user.WebAuthnID(), handle) {
			return nil, passkeyInvalid
		}
		var key wa.Credential
		if e = json.Unmarshal(raw, &key); e != nil {
			return nil, e
		}
		user.keys = []wa.Credential{key}
		return user, nil
	}
	_, credential, err := rp.Web.ValidatePasskeyLogin(lookup, challenge.data, parsed)
	if err != nil || !credential.Flags.UserVerified || credential.Authenticator.CloneWarning {
		return nil, passkeyInvalid
	}
	raw, err := json.Marshal(credential)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE lifeos_passkey SET credential=$2 WHERE id=$1", id, raw); err != nil {
		return nil, err
	}
	// ValidatePasskeyLogin has verified this single-use, RP-bound assertion,
	// including authenticator user verification. Password logins still require verifyFactor.
	return issuePasskeySession(s, w, r, tx, user.ID, id)
}

func completePasskeyFactor(s *platform.Server, w http.ResponseWriter, r *http.Request, tx *sql.Tx, rp passkeyRP, input passkeyInput) (any, error) {
	ctx := r.Context()
	hash := platform.Digest(input.RequestID)
	var user, id string
	var attempts int
	err := tx.QueryRowContext(ctx, `SELECT c.member,c.passkey,c.attempts FROM lifeos_passkey_challenge c
		JOIN lifeos_passkey p ON p.id=c.passkey AND p.member=c.member AND p.rp_id=c.rp_id
		JOIN members m ON m.id=c.member AND m.active
		JOIN lifeos_authenticator a ON a.member=c.member AND a.active
		WHERE c.key_hash=$1 AND c.purpose='factor' AND c.rp_id=$2 AND c.origin=$3
		AND c.expires>clock_timestamp() AND c.attempts<5 FOR UPDATE OF c FOR SHARE OF m,p`,
		hash, rp.id, rp.Origin).Scan(&user, &id, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, passkeyInvalid
	}
	if err != nil {
		return nil, err
	}
	if err = VerifyFactor(s, ctx, tx, user, input.Code); err != nil {
		if !errors.Is(err, factorRequired) {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE lifeos_passkey_challenge SET attempts=attempts+1 WHERE key_hash=$1", hash); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		if attempts >= 4 {
			return nil, passkeyInvalid
		}
		return nil, factorRequired
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_passkey_challenge WHERE key_hash=$1", hash); err != nil {
		return nil, err
	}
	return issuePasskeySession(s, w, r, tx, user, id)
}

func issuePasskeySession(s *platform.Server, w http.ResponseWriter, r *http.Request, tx *sql.Tx, user, id string) (any, error) {
	ctx := r.Context()
	token := platform.RandomID()
	key := platform.Digest(token)
	if _, err := tx.ExecContext(ctx, "UPDATE lifeos_passkey SET last_used_at=clock_timestamp() WHERE id=$1 AND member=$2", id, user); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO sessions(digest,member,expires) VALUES($1,$2,now()+interval '14 days')", key, user); err != nil {
		return nil, err
	}
	if err := platform.RegisterDevice(ctx, tx, r, user, key); err != nil {
		return nil, err
	}
	if err := platform.SecurityAudit(ctx, tx, user, "passkey-login", key); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if r.Header.Get("X-Client") == "android" {
		return map[string]any{"ok": true, "token": token}, nil
	}
	s.Cookie(w, token, 14*86400)
	return platform.Done, nil
}
