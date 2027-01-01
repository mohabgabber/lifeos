package platform

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"golang.org/x/crypto/argon2"
	"golang.org/x/text/currency"
	"lifeos/backend/internal/finance"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

type Member struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	Disabled      bool   `json:"disabled,omitempty"`
	Restricted    bool   `json:"restricted,omitempty"`
	AvatarVersion int    `json:"avatarVersion,omitempty"`
}

type Credentials struct {
	Name, Email, Password, Household, Currency, SetupKey, Token, CurrentPassword, Code, Confirmation, Locale, TimeZone, Role string
	FinanceEnabled                                                                                                           *bool
}

func CleanName(name string) bool {
	return strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= 100 && !strings.ContainsAny(name, "\r\n")
}

func CleanEmail(addr string) bool {
	parsed, err := mail.ParseAddress(addr)
	return err == nil && parsed.Address == addr && len(addr) <= 254 && !strings.ContainsAny(addr, "\r\n")
}

func PasswordValid(p string) bool { return utf8.RuneCountInString(p) >= 12 && len(p) <= 256 }

func (s *Server) Hash(p, salt string) string {
	s.PasswordSlots <- struct{}{}
	defer func() { <-s.PasswordSlots }()
	h := argon2.IDKey([]byte(p), []byte(salt), 3, 64*1024, 2, 32)
	return "argon2id-v1$" + salt + "$" + base64.RawStdEncoding.EncodeToString(h)
}

func (s *Server) Matches(p, encoded string) bool {
	parts := strings.Split(encoded, "$")
	salt := "dummy-login-salt"
	if len(parts) == 3 {
		salt = parts[1]
	}
	return subtle.ConstantTimeCompare([]byte(s.Hash(p, salt)), []byte(encoded)) == 1
}

func MailReady() bool { return os.Getenv("SMTP_ADDR") != "" && CleanEmail(os.Getenv("SMTP_FROM")) }

const FreshInstall = "SELECT NOT EXISTS(SELECT FROM installation) AND NOT EXISTS(SELECT FROM household) AND NOT EXISTS(SELECT FROM members)"

func (s *Server) Status(w http.ResponseWriter, r *http.Request) (any, error) {
	var fresh bool
	err := s.Db.QueryRowContext(r.Context(), FreshInstall).Scan(&fresh)
	authenticated := s.HasSession(r)
	// Older native clients need the currency list before restoring their session.
	if !fresh && !authenticated && !NativeClient(r) {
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
	return map[string]any{"apiVersion": 1, "authenticated": authenticated, "fresh": fresh, "setupKeyRequired": fresh && s.SetupKey != "", "smtp": authenticated && MailReady(), "currencies": codes}, err
}

func SessionDigest(r *http.Request) string {
	if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return Digest(tok)
	}
	c, err := r.Cookie("ledger")
	if err != nil {
		return ""
	}
	return Digest(c.Value)
}

func (s *Server) Cookie(w http.ResponseWriter, token string, ttl int) {
	http.SetCookie(w, &http.Cookie{Name: "ledger", Value: token, Path: "/", MaxAge: ttl, HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteStrictMode})
}

func SessionMember(ctx context.Context, tx *sql.Tx, r *http.Request) (Member, error) {
	var m Member
	err := tx.QueryRowContext(ctx, `SELECT m.id,m.name,m.email,m.role FROM members m JOIN sessions s ON m.id=s.member
 WHERE s.digest=$1 AND s.expires>now() AND m.active FOR SHARE OF m,s`, SessionDigest(r)).Scan(&m.ID, &m.Name, &m.Email, &m.Role)
	if errors.Is(err, sql.ErrNoRows) {
		err = Unauthenticated
	}
	return m, err
}

func Who(ctx context.Context, tx *sql.Tx, r *http.Request) (Member, error) {
	m, err := SessionMember(ctx, tx, r)
	if err != nil {
		return Member{}, err
	}
	var enabled bool
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(a.finance_enabled,true),coalesce(a.restricted,false) FROM members m
	 LEFT JOIN lifeos_access a ON a.member=m.id WHERE m.id=$1`, m.ID).Scan(&enabled, &m.Restricted); err != nil {
		return Member{}, err
	}
	if !enabled && m.Role != "owner" {
		return Member{}, Problem{403, "Finance access is disabled"}
	}
	if m.Restricted && r.Method != "GET" && r.Method != "HEAD" {
		if _, err = tx.ExecContext(ctx, "SELECT set_config('lifeos.restricted','yes',true)"); err != nil {
			return Member{}, err
		}
	}
	lock, err := FinanceLock(ctx, tx, m.ID, SessionDigest(r))
	if err != nil {
		return Member{}, err
	}
	if lock.Locked {
		return Member{}, FinanceLocked
	}
	return m, nil
}

var requestLimited = Problem{429, "Too many attempts. Try again in 10 minutes."}

func (s *Server) Limit(ctx context.Context, bucket string, max int) error {
	var hits int
	err := s.Db.QueryRowContext(ctx, `INSERT INTO limits VALUES($1,1,now()+interval '10 minutes')
 ON CONFLICT(bucket) DO UPDATE SET hits=CASE WHEN limits.expires<now() THEN 1 ELSE limits.hits+1 END,
 expires=CASE WHEN limits.expires<now() THEN excluded.expires ELSE limits.expires END RETURNING hits`, Digest(bucket)).Scan(&hits)
	if err != nil {
		return err
	}
	if hits > max {
		return requestLimited
	}
	return nil
}

func (s *Server) Send(email, subject, link string) bool {
	if s.Deliver != nil {
		return s.Deliver(email, subject, link)
	}
	if !MailReady() {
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

func NativeClient(r *http.Request) bool {
	c := r.Header.Get("X-Client")
	return c == "android" || c == "windows"
}
