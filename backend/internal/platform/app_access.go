package platform

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"net/http"
	"time"
)

// Academy still uses distinct storage namespaces so existing encrypted
// libraries do not need migration. None has an aggregate storage quota.
func AcademyStorage(app string) bool {
	return app == "learning" || app == "research" || app == "academy"
}

func EffectiveAppQuota(app string, mb int) int {
	if AcademyStorage(app) {
		return 0
	}
	return mb
}

type AppSession struct {
	Member
	App, Session               string
	Allowed, Protected, Locked bool
	Until                      time.Time
	Quota, CinemaAge           int
}

type AppRequest struct {
	Ctx context.Context `json:"-"`
	Tx  *sql.Tx         `json:"-"`
	AppSession
}

type AppSecurityInput struct {
	Member       string `json:"member"`
	Enabled      bool   `json:"enabled"`
	Quota        int    `json:"quotaMB"`
	Version      int    `json:"version"`
	PIN          string `json:"pin"`
	Confirmation string `json:"confirmation"`
	Password     string `json:"currentPassword"`
	Code         string `json:"code"`
}

type Fields = map[string]any

func AppProof(app, subject, purpose, value string) (string, error) {
	secret, err := SecurityKey("apps/" + app + "/" + subject + "/" + purpose)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, secret)
	_, _ = m.Write([]byte(value))
	return base64.StdEncoding.EncodeToString(m.Sum(nil)), nil
}

func AppSeal(app, owner, scope string, raw []byte, encrypt bool) ([]byte, error) {
	key, err := SecurityKey("apps/" + app + "/" + owner + "/storage")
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

func (s *Server) AppSession(ctx context.Context, tx *sql.Tx, r *http.Request, app string) (AppSession, error) {
	who, err := SessionMember(ctx, tx, r)
	a := AppSession{Member: who, Session: SessionDigest(r), App: app}
	if err != nil {
		return a, err
	}
	return s.AppPolicy(ctx, tx, a)
}

// Apply the same policy after a session has been verified by the caller.
func (s *Server) AppPolicy(ctx context.Context, tx *sql.Tx, a AppSession) (AppSession, error) {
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
	a.Quota = EffectiveAppQuota(app, a.Quota)
	if grant.Valid && grant.Time.Before(a.Until) {
		a.Until = grant.Time
	}
	a.Locked = a.Protected && !grant.Valid
	if a.Role == "owner" {
		a.Allowed = true
	}
	if app == MindJournal {
		parent, e := s.AppPolicy(ctx, tx, AppSession{Member: a.Member, Session: a.Session, App: "mind"})
		if e != nil {
			return a, e
		}
		if e = parent.Check(); e != nil {
			return a, e
		}
		a.Allowed = parent.Allowed
		if parent.Until.Before(a.Until) {
			a.Until = parent.Until
		}
	}
	return a, nil
}

func (a AppSession) Check() error {
	if !a.Allowed {
		return Forbidden
	}
	if a.Locked || !time.Now().Before(a.Until) {
		return Problem{423, "Unlock this app to continue"}
	}
	return nil
}

func AppRevoke(ctx context.Context, tx *sql.Tx, app, id string) error {
	if app == "music" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM lifeos_podcast_ticket WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", id); err != nil {
			return err
		}
	}
	if app == "mind" {
		if err := AppRevoke(ctx, tx, MindJournal, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM lifeos_file_ticket WHERE app=$1 AND session_key IN (SELECT digest FROM sessions WHERE member=$2)", app, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE app=$1 AND member=$2", app, id)
	return err
}
