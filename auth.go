package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"lifeos/internal/finance"
	"golang.org/x/crypto/argon2"
	"golang.org/x/text/currency"
)

type member struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	Disabled      bool   `json:"disabled,omitempty"`
	Restricted    bool   `json:"restricted,omitempty"`
	AvatarVersion int    `json:"avatarVersion,omitempty"`
}
type credentials struct {
	Name, Email, Password, Household, Currency, SetupKey, Token, CurrentPassword, Code, Confirmation, Locale, TimeZone, Role string
	FinanceEnabled                                                                                                           *bool
}

func cleanName(name string) bool {
	return strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= 100 && !strings.ContainsAny(name, "\r\n")
}
func cleanEmail(addr string) bool {
	parsed, err := mail.ParseAddress(addr)
	return err == nil && parsed.Address == addr && len(addr) <= 254 && !strings.ContainsAny(addr, "\r\n")
}
func passwordValid(p string) bool { return utf8.RuneCountInString(p) >= 12 && len(p) <= 256 }
func (s *server) hash(p, salt string) string {
	s.passwordSlots <- struct{}{}
	defer func() { <-s.passwordSlots }()
	h := argon2.IDKey([]byte(p), []byte(salt), 3, 64*1024, 2, 32)
	return "argon2id-v1$" + salt + "$" + base64.RawStdEncoding.EncodeToString(h)
}
func (s *server) matches(p, encoded string) bool {
	parts := strings.Split(encoded, "$")
	salt := "dummy-login-salt"
	if len(parts) == 3 {
		salt = parts[1]
	}
	return subtle.ConstantTimeCompare([]byte(s.hash(p, salt)), []byte(encoded)) == 1
}
func mailReady() bool { return os.Getenv("SMTP_ADDR") != "" && cleanEmail(os.Getenv("SMTP_FROM")) }

const freshInstall = "SELECT NOT EXISTS(SELECT FROM installation) AND NOT EXISTS(SELECT FROM household) AND NOT EXISTS(SELECT FROM members)"

func (s *server) status(w http.ResponseWriter, r *http.Request) (any, error) {
	var fresh bool
	err := s.db.QueryRowContext(r.Context(), freshInstall).Scan(&fresh)
	authenticated := s.hasSession(r)
	// Older native clients need the currency list before restoring their session.
	if !fresh && !authenticated && !nativeClient(r) {
		return map[string]bool{"fresh": false, "authenticated": false}, err
	}
	var codes []string
	seen := map[string]bool{}
	for it := currency.Query(); it.Next(); {
		code := it.Unit().String()
		if !seen[code] && finance.ValidCurrency(code) {
			codes = append(codes, code)
			seen[code] = true
		}
	}
	return map[string]any{"apiVersion": 1, "authenticated": authenticated, "fresh": fresh, "setupKeyRequired": fresh && s.setupKey != "", "smtp": authenticated && mailReady(), "currencies": codes}, err
}
func sessionDigest(r *http.Request) string {
	if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return digest(tok)
	}
	c, err := r.Cookie("ledger")
	if err != nil {
		return ""
	}
	return digest(c.Value)
}
func (s *server) cookie(w http.ResponseWriter, token string, ttl int) {
	http.SetCookie(w, &http.Cookie{Name: "ledger", Value: token, Path: "/", MaxAge: ttl, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode})
}
func sessionMember(ctx context.Context, tx *sql.Tx, r *http.Request) (member, error) {
	var m member
	err := tx.QueryRowContext(ctx, `SELECT m.id,m.name,m.email,m.role FROM members m JOIN sessions s ON m.id=s.member
 WHERE s.digest=$1 AND s.expires>now() AND m.active FOR SHARE OF m,s`, sessionDigest(r)).Scan(&m.ID, &m.Name, &m.Email, &m.Role)
	if errors.Is(err, sql.ErrNoRows) {
		err = unauthenticated
	}
	return m, err
}
func who(ctx context.Context, tx *sql.Tx, r *http.Request) (member, error) {
	m, err := sessionMember(ctx, tx, r)
	if err != nil {
		return member{}, err
	}
	var enabled bool
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(a.finance_enabled,true),coalesce(a.restricted,false) FROM members m
	 LEFT JOIN lifeos_access a ON a.member=m.id WHERE m.id=$1`, m.ID).Scan(&enabled, &m.Restricted); err != nil {
		return member{}, err
	}
	if !enabled && m.Role != "owner" {
		return member{}, problem{403, "Finance access is disabled"}
	}
	if m.Restricted && r.Method != "GET" && r.Method != "HEAD" {
		if _, err = tx.ExecContext(ctx, "SELECT set_config('lifeos.restricted','yes',true)"); err != nil {
			return member{}, err
		}
	}
	lock, err := financeLock(ctx, tx, m.ID, sessionDigest(r))
	if err != nil {
		return member{}, err
	}
	if lock.Locked {
		return member{}, financeLocked
	}
	return m, nil
}

var requestLimited = problem{429, "Too many attempts. Try again in 10 minutes."}

func (s *server) limit(ctx context.Context, bucket string, max int) error {
	var hits int
	err := s.db.QueryRowContext(ctx, `INSERT INTO limits VALUES($1,1,now()+interval '10 minutes')
 ON CONFLICT(bucket) DO UPDATE SET hits=CASE WHEN limits.expires<now() THEN 1 ELSE limits.hits+1 END,
 expires=CASE WHEN limits.expires<now() THEN excluded.expires ELSE limits.expires END RETURNING hits`, digest(bucket)).Scan(&hits)
	if err != nil {
		return err
	}
	if hits > max {
		return requestLimited
	}
	return nil
}
func (s *server) auth(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	route := strings.TrimPrefix(r.URL.Path, "/api/")
	if route == "logout" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE digest=$1", sessionDigest(r))
		s.cookie(w, "", -1)
		return done, err
	}
	if err := s.limit(ctx, "auth:"+s.peer(r), 30); err != nil {
		return nil, err
	}
	var c credentials
	if err := decode(r, &c); err != nil {
		return nil, err
	}
	c.Email = strings.ToLower(strings.TrimSpace(c.Email))
	c.Name = strings.TrimSpace(c.Name)
	c.Household = strings.TrimSpace(c.Household)
	if route == "login" {
		if !cleanEmail(c.Email) {
			return nil, bad("Enter a valid email")
		}
		if err := s.passwordAttempt(ctx, w, c.Email); err != nil {
			return nil, err
		}
	}
	if route == "login" && !passwordValid(c.Password) {
		return nil, problem{401, "Email or password is incorrect"}
	}
	if !passwordValid(c.Password) {
		return nil, bad("Use at least 12 characters and at most 256 bytes")
	}
	if (route == "join" || route == "setup") && !cleanName(c.Name) {
		return nil, bad("Enter your name")
	}
	if route == "setup" {
		if c.Confirmation != "" && c.Password != c.Confirmation {
			return nil, bad("Passwords do not match")
		}
		if !cleanName(c.Household) || !cleanEmail(c.Email) || !finance.ValidCurrency(c.Currency) {
			return nil, bad("Check household name, email and currency")
		}
		if subtle.ConstantTimeCompare([]byte(c.SetupKey), []byte(s.setupKey)) != 1 {
			return nil, forbidden
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Serialize link issuance and consumption with removal and profile changes.
	// Always lock the household before a member or link.
	if route == "join" {
		if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR SHARE"); err != nil {
			return nil, err
		}
	}
	id := randomID()
	switch route {
	case "login":
		var hash string
		err = tx.QueryRowContext(ctx, "SELECT id,hash FROM members WHERE email=$1 AND active FOR SHARE", c.Email).Scan(&id, &hash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if !s.matches(c.Password, hash) {
			return nil, problem{401, "Email or password is incorrect"}
		}
	case "setup", "join":
		role := "member"
		var restricted bool
		enabled := true
		if route == "setup" {
			role = "owner"
			var fresh bool
			if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951082)"); err != nil {
				return nil, err
			}
			if err = tx.QueryRowContext(ctx, freshInstall).Scan(&fresh); err != nil {
				return nil, err
			}
			if !fresh {
				return nil, problem{409, "This household already exists. Ask the owner for an invitation."}
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO household(name,currency) VALUES($1,$2)", c.Household, c.Currency); err != nil {
				return nil, err
			}
		} else {
			var link string
			err = tx.QueryRowContext(ctx, `SELECT l.id,l.email,coalesce(i.restricted,false),coalesce(i.finance_enabled,true) FROM links l
			 LEFT JOIN lifeos_invite i ON i.link=l.id WHERE l.digest=$1 AND l.kind='invite' AND l.expires>now() FOR UPDATE OF l`, digest(c.Token)).Scan(&link, &c.Email, &restricted, &enabled)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, bad("Invitation expired or already used")
			}
			if err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE id=$1", link); err != nil {
				return nil, err
			}
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO members(id,email,name,hash,role) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(email) DO UPDATE SET active=true,name=excluded.name,hash=excluded.hash
 WHERE NOT members.active AND members.role='member' AND excluded.role='member'
 RETURNING id`, id, c.Email, c.Name, s.hash(c.Password, randomID()), role).Scan(&id)
		if err != nil {
			return nil, err
		}
		if route == "join" {
			if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_access(member,restricted,finance_enabled) VALUES($1,$2,$3)
			  ON CONFLICT(member) DO UPDATE SET restricted=$2,finance_enabled=$3,version=lifeos_access.version+1`, id, restricted, enabled); err != nil {
				return nil, err
			}
		}
		if c.Locale != "" || c.TimeZone != "" {
			p := s.defaults()
			if c.Locale != "" && c.Locale != "ar" {
				p.Locale = c.Locale
			}
			if c.TimeZone != "" {
				p.TimeZone = c.TimeZone
			}
			if err = p.validate(); err != nil {
				return nil, err
			}
			if err = insertPreferences(ctx, tx, id, p); err != nil {
				return nil, err
			}
		}
	default:
		return nil, missing
	}
	if route == "login" || route == "join" {
		if err = s.verifyFactor(ctx, tx, id, c.Code); err != nil {
			return nil, err
		}
	}
	if route == "login" {
		if err = clearPasswordAttempts(ctx, tx, c.Email); err != nil {
			return nil, err
		}
	}
	token := randomID()
	if _, err = tx.ExecContext(ctx, "INSERT INTO sessions VALUES($1,$2,now()+interval '14 days')", digest(token), id); err != nil {
		return nil, err
	}
	if err = registerDevice(ctx, tx, r, id, digest(token)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if route == "setup" {
		select {
		case s.initialized <- struct{}{}:
		default:
		}
	}
	if nativeClient(r) {
		return map[string]any{"ok": true, "token": token}, nil
	}
	s.cookie(w, token, 14*86400)
	return done, nil
}

func (s *server) manage(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var instance string
	if err = tx.QueryRowContext(ctx, "SELECT name FROM household FOR UPDATE").Scan(&instance); err != nil {
		return nil, err
	}
	// Account and household controls authenticate independently of any app PIN.
	me, err := sessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if me.Role != "owner" && r.URL.Path != "/api/profile" {
		return nil, forbidden
	}
	if r.Pattern == "POST /api/members/{id}/reset" {
		return s.ownerReset(tx, r, me)
	}
	if r.Method == "DELETE" {
		var result sql.Result
		action := "invitation-revoked"
		if strings.HasPrefix(r.URL.Path, "/api/members/") {
			action = "member-removed"
			id := r.PathValue("id")
			if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE email=(SELECT email FROM members WHERE id=$1 AND role='member')", id); err != nil {
				return nil, err
			}
			result, err = tx.ExecContext(ctx, "UPDATE members SET active=false WHERE id=$1 AND active AND role='member'", id)
			if err != nil {
				return nil, err
			}
			// The household lock also serializes the schedule worker. Keep
			// already posted entries, but require an explicit resume even if
			// the former member is invited back under the same identity.
			if count, _ := result.RowsAffected(); count > 0 {
				if _, err = tx.ExecContext(ctx, pauseSchedules+" AND owner=$1", id); err != nil {
					return nil, err
				}
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1", id); err != nil {
				return nil, err
			}
		} else {
			result, err = tx.ExecContext(ctx, "DELETE FROM links WHERE id=$1 AND kind='invite'", r.PathValue("id"))
		}
		if err != nil {
			return nil, err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return nil, missing
		}
		if err = householdEvent(ctx, tx, me.ID, action, r.PathValue("id")); err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	var c credentials
	if err = decode(r, &c); err != nil {
		return nil, err
	}
	if r.URL.Path == "/api/profile" {
		if !cleanName(c.Name) {
			return nil, bad("Enter your name")
		}
		if c.Household != "" && c.Household != instance {
			if me.Role != "owner" {
				return nil, forbidden
			}
			if !cleanName(c.Household) {
				return nil, bad("Enter a household name")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE household SET name=$1", strings.TrimSpace(c.Household)); err != nil {
				return nil, err
			}
		}
		if c.Password != "" {
			if err = s.limit(ctx, "change-password:"+me.ID, 6); err != nil {
				return nil, err
			}
			if !passwordValid(c.Password) {
				return nil, bad("Use at least 12 characters and at most 256 bytes")
			}
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
				return nil, err
			}
			if !s.matches(c.CurrentPassword, hash) {
				return nil, bad("Check the current password")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE members SET hash=$1 WHERE id=$2", s.hash(c.Password, randomID()), me.ID); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1 AND digest<>$2", me.ID, sessionDigest(r)); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE email=$1 AND kind='reset'", me.Email); err != nil {
				return nil, err
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE members SET name=$1 WHERE id=$2", strings.TrimSpace(c.Name), me.ID); err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if !cleanEmail(email) {
		return nil, bad("Enter a valid email address")
	}
	var exists, returning bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM members WHERE email=$1 AND active),EXISTS(SELECT FROM members WHERE email=$1 AND NOT active)", email).Scan(&exists, &returning); err != nil {
		return nil, err
	}
	if exists {
		return nil, problem{409, "That email already belongs to a member"}
	}
	if c.Role != "" && c.Role != "member" && c.Role != "restricted" {
		return nil, bad("Choose an adult or restricted member")
	}
	token, linkID := randomID(), randomID()
	_, err = tx.ExecContext(ctx, `INSERT INTO links VALUES($1,$2,'invite',$3,now()+interval '7 days')
 ON CONFLICT(email,kind) DO UPDATE SET id=excluded.id,digest=excluded.digest,expires=excluded.expires`, linkID, digest(token), email)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_invite(link,restricted,finance_enabled,delivery) VALUES($1,$2,coalesce($3::bool,true),'pending')
	 ON CONFLICT(link) DO UPDATE SET restricted=CASE WHEN $4::text='' THEN lifeos_invite.restricted ELSE excluded.restricted END,
	 finance_enabled=coalesce($3,lifeos_invite.finance_enabled),delivery='pending'`, linkID, c.Role == "restricted", c.FinanceEnabled, c.Role); err != nil {
		return nil, err
	}
	if err = householdEvent(ctx, tx, me.ID, "invited", linkID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	link := s.origin + "/#join=" + token
	sent := s.send(email, "Join your LifeOS household", link)
	delivery := "not-configured"
	if sent {
		delivery = "sent"
	} else if mailReady() || s.deliver != nil {
		delivery = "failed"
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE lifeos_invite SET delivery=$1 WHERE link=$2", delivery, linkID); err != nil {
		return nil, err
	}
	if !returning && delivery == "failed" && mailReady() {
		if err = s.queueInviteRetry(ctx, linkID, token); err != nil {
			return nil, err
		}
	}
	// A copyable reactivation link would let the inviter read the former
	// member's private ledger. Require delivery to the original address.
	if returning {
		link = ""
		if !sent {
			s.db.ExecContext(ctx, "DELETE FROM links WHERE digest=$1", digest(token))
			return nil, problem{502, "Restoring a member requires delivery to their original email"}
		}
	}
	return map[string]any{"ok": true, "link": link, "sent": sent}, nil
}

func (s *server) send(email, subject, link string) bool {
	if s.deliver != nil {
		return s.deliver(email, subject, link)
	}
	if !mailReady() {
		return false
	}
	addr := os.Getenv("SMTP_ADDR")
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	if port == "465" {
		conn = tls.Client(conn, cfg)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return false
	}
	defer client.Close()
	if port != "465" && client.StartTLS(cfg) != nil {
		return false
	}
	if username := os.Getenv("SMTP_USER"); username != "" && client.Auth(smtp.PlainAuth("", username, os.Getenv("SMTP_PASSWORD"), host)) != nil {
		return false
	}
	from := os.Getenv("SMTP_FROM")
	if client.Mail(from) != nil || client.Rcpt(email) != nil {
		return false
	}
	body, err := client.Data()
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(body, "From: LifeOS <%s>\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n\r\n%s\r\n\r\nThis link is for your account only. Ignore it if unexpected.\r\n", from, email, subject, subject, link)
	return err == nil && body.Close() == nil
}

func nativeClient(r *http.Request) bool {
	c := r.Header.Get("X-Client")
	return c == "android" || c == "windows"
}
