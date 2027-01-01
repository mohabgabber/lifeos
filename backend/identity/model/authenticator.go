package model

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"lifeos/backend/internal/platform"
	"net/url"
	"strings"
	"time"
)

func factorCipher(memberID string) (cipher.AEAD, error) {
	key, err := platform.SecurityKey("authenticator/" + memberID)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// RFC 6238, six digits, 30-second intervals. SHA-1 here is the HMAC
// algorithm used by the default authenticator-app provisioning profile.
func MatchTOTP(secret []byte, code string, now time.Time, last int64) (int64, bool) {
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return 0, false
	}
	for _, delta := range []int64{0, -1, 1} {
		step := now.Unix()/30 + delta
		if step <= last {
			continue
		}
		mac := hmac.New(sha1.New, secret)
		mac.Write(binary.BigEndian.AppendUint64(nil, uint64(step)))
		sum := mac.Sum(nil)
		offset := int(sum[len(sum)-1] & 15)
		number := (binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff) % 1000000
		if subtle.ConstantTimeCompare([]byte(code), []byte(fmt.Sprintf("%06d", number))) == 1 {
			return step, true
		}
	}
	return 0, false
}

var factorRequired = platform.Problem{Code: 428, Text: "Enter your authenticator or recovery code"}

func VerifyFactor(s *platform.Server, ctx context.Context, tx *sql.Tx, id, code string) error {
	var encrypted []byte
	var last int64
	err := tx.QueryRowContext(ctx, "SELECT encrypted,last_step FROM lifeos_authenticator WHERE member=$1 AND active FOR UPDATE", id).Scan(&encrypted, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	code = strings.TrimSpace(code)
	if len(code) > 6 {
		res, err := tx.ExecContext(ctx, `DELETE FROM lifeos_recovery WHERE member=$1 AND hash=$2`, id, platform.Digest(id+"\x00"+strings.ToUpper(strings.ReplaceAll(code, "-", ""))))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return platform.SecurityAudit(ctx, tx, id, "recovery-code", "")
		}
		return factorRequired
	}
	if len(code) != 6 {
		return factorRequired
	}
	aead, err := factorCipher(id)
	if err != nil {
		return err
	}
	secret, err := aead.Open(nil, nil, encrypted, []byte(id))
	if err != nil {
		return platform.Problem{Code: 503, Text: "Authenticator unavailable. Use a recovery code."}
	}
	step, ok := MatchTOTP(secret, code, time.Now(), last)
	if !ok {
		return factorRequired
	}
	_, err = tx.ExecContext(ctx, "UPDATE lifeos_authenticator SET last_step=$1 WHERE member=$2", step, id)
	return err
}

func changeAuthenticator(s *platform.Server, ctx context.Context, tx *sql.Tx, me platform.Member, session, action, code string) (any, error) {
	if action == "totp/disable" {
		_, err := tx.ExecContext(ctx, "DELETE FROM lifeos_authenticator WHERE member=$1", me.ID)
		return platform.Done, err
	}
	aead, err := factorCipher(me.ID)
	if err != nil {
		return nil, err
	}
	b32 := base32.StdEncoding.WithPadding(base32.NoPadding)
	if action == "totp/start" {
		secret := make([]byte, 20)
		if _, err = rand.Read(secret); err != nil {
			return nil, err
		}
		enc := aead.Seal(nil, nil, secret, []byte(me.ID))
		res, err := tx.ExecContext(ctx, `INSERT INTO lifeos_authenticator(member,encrypted,pending_session) VALUES($1,$2,$3)
    ON CONFLICT(member) DO UPDATE SET encrypted=excluded.encrypted,started=now(),pending_session=excluded.pending_session
    WHERE NOT lifeos_authenticator.active`, me.ID, enc, session)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, platform.Problem{Code: 409, Text: "An authenticator is already linked"}
		}
		key := b32.EncodeToString(secret)
		return map[string]string{"secret": key, "uri": "otpauth://totp/LifeOS:" + url.PathEscape(me.Email) + "?issuer=LifeOS&secret=" + key + "&digits=6&period=30&algorithm=SHA1"}, nil
	}
	var enc []byte
	err = tx.QueryRowContext(ctx, `SELECT encrypted FROM lifeos_authenticator WHERE member=$1 AND pending_session=$2
    AND NOT active AND started>now()-interval '10 minutes' FOR UPDATE`, me.ID, session).Scan(&enc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Bad("Start authenticator setup again")
	}
	if err != nil {
		return nil, err
	}
	secret, err := aead.Open(nil, nil, enc, []byte(me.ID))
	if err != nil {
		return nil, err
	}
	step, ok := MatchTOTP(secret, strings.TrimSpace(code), time.Now(), -1)
	if !ok {
		return nil, platform.Bad("Check your authenticator code")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE lifeos_authenticator SET active=true,pending_session=NULL,last_step=$1 WHERE member=$2", step, me.ID); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1 AND digest<>$2", me.ID, session); err != nil {
		return nil, err
	}
	codes := []string{}
	for i := 0; i < 10; i++ {
		raw := make([]byte, 15)
		if _, err = rand.Read(raw); err != nil {
			return nil, err
		}
		value := b32.EncodeToString(raw)
		if _, err = tx.ExecContext(ctx, "INSERT INTO lifeos_recovery(member,hash) VALUES($1,$2)", me.ID, platform.Digest(me.ID+"\x00"+value)); err != nil {
			return nil, err
		}
		codes = append(codes, value[:6]+"-"+value[6:12]+"-"+value[12:18]+"-"+value[18:])
	}
	return map[string]any{"recoveryCodes": codes}, nil
}
