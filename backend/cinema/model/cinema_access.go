package model

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"errors"
	"lifeos/backend/internal/platform"
	"net/http"
	"time"
)

const CinemaRoot = "/api/v1/cinema/"

var CinemaLocked = platform.Problem{Code: 423, Text: "Unlock Cinema to continue"}

type CinemaActor struct {
	platform.Member
	Session, Proof             string    `json:"-"`
	Quota, Age                 int       `json:"-"`
	Enabled, Protected, Locked bool      `json:"-"`
	Expires                    time.Time `json:"-"`
}

func (a CinemaActor) Hidden() bool { return a.Proof != "" }

func CinemaMember(ctx context.Context, tx *sql.Tx, r *http.Request) (CinemaActor, error) {
	me, err := platform.SessionMember(ctx, tx, r)
	a := CinemaActor{Member: me, Session: platform.SessionDigest(r)}
	if err != nil {
		return a, err
	}
	var until sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT coalesce(p.enabled,true),CASE WHEN p.unlimited THEN 0 ELSE coalesce(p.quota_mb,0) END,coalesce(p.max_age,CASE WHEN l.restricted THEN 12 ELSE 18 END),
 coalesce(l.restricted,false),EXISTS(SELECT FROM lifeos_app_lock WHERE member=m.id AND app='cinema'),
 (SELECT expires FROM lifeos_app_grant WHERE session_key=$2 AND member=m.id AND app='cinema' AND expires>clock_timestamp())
 FROM members m LEFT JOIN cinema_access p ON p.member=m.id LEFT JOIN lifeos_access l ON l.member=m.id WHERE m.id=$1`, a.ID, a.Session).Scan(&a.Enabled, &a.Quota, &a.Age, &a.Restricted, &a.Protected, &until)
	if err != nil {
		return a, err
	}
	a.Locked = a.Protected && !until.Valid
	a.Expires = until.Time
	if me.Role == "owner" {
		a.Enabled = true
		a.Age = 18
		a.Quota = 0
	}
	return a, nil
}

func (a *CinemaActor) Authorize(ctx context.Context, tx *sql.Tx, proof string) error {
	if !a.Enabled {
		return platform.Forbidden
	}
	if a.Locked {
		return CinemaLocked
	}
	if proof == "" {
		return nil
	}
	if a.Restricted || a.Age < 18 {
		return platform.Forbidden
	}
	var until time.Time
	err := tx.QueryRowContext(ctx, `SELECT expires FROM cinema_grant WHERE session_key=$1 AND member=$2 AND proof=$3 AND expires>clock_timestamp() FOR SHARE`, a.Session, a.ID, proof).Scan(&until)
	if errors.Is(err, sql.ErrNoRows) {
		return CinemaLocked
	}
	if err != nil {
		return err
	}
	a.Proof = proof
	if a.Expires.IsZero() || until.Before(a.Expires) {
		a.Expires = until
	}
	return nil
}

func CinemaMAC(id, purpose, value string) ([]byte, error) {
	key, err := platform.SecurityKey("cinema/" + purpose + "/" + id)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return mac.Sum(nil), nil
}

// Even a database-only backup cannot expose file contents, names, searches or
// viewing history. The operator with the live server key can decrypt objects.
func CinemaCrypt(id string, hidden bool, context string, data []byte, seal bool) ([]byte, error) {
	space := "library/"
	if hidden {
		space = "personal/"
	}
	key, err := platform.SecurityKey("cinema/content/" + space + id)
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
	if seal {
		return box.Seal(nil, nil, data, []byte(context)), nil
	}
	return box.Open(nil, nil, data, []byte(context))
}

type CinemaAccessInput struct {
	Sequence string `json:"sequence"`
	PIN      string `json:"pin"`
	Confirm  string `json:"confirmation"`
	Password string `json:"currentPassword"`
	Code     string `json:"code"`
	Recovery string `json:"recovery"`
	Target   string `json:"member"`
	Quota    int    `json:"quotaMB"`
	Age      int    `json:"age"`
	Enabled  bool   `json:"enabled"`
	Version  int    `json:"version"`
}

func RevokeCinema(ctx context.Context, tx *sql.Tx, session string, full bool) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM cinema_grant WHERE session_key=$1", session); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE session_key=$1 AND ($2 OR proof<>'')", session, full); err != nil {
		return err
	}
	if full {
		_, err := tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE session_key=$1 AND app='cinema'", session)
		return err
	}
	return nil
}
