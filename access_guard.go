package main

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Only a configured reverse proxy may supply the client address. Collapse
// IPv6 hosts in the same /64 so privacy addresses share an attempt budget.
func (s *server) peer(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap()
	if s.secure {
		for _, raw := range strings.Split(os.Getenv("TRUSTED_PROXY_CIDRS"), ",") {
			prefix, e := netip.ParsePrefix(strings.TrimSpace(raw))
			if e == nil && prefix.Contains(ip) {
				if actual, e := netip.ParseAddr(r.Header.Get("X-Real-IP")); e == nil {
					ip = actual.Unmap()
				}
				break
			}
		}
	}
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

var passwordWindows = []struct{ attempts, seconds int }{{5, 600}, {10, 3600}, {15, 86400}}

func passwordBucket(email string, seconds int) string {
	return digest("password:" + strconv.Itoa(seconds) + ":" + email)
}

// Reserve a slot before any account lookup or Argon2 work. PostgreSQL
// serializes concurrent attempts across replicas. Rejected requests never
// extend an existing lock. A completed login clears this account's counters.
func (s *server) passwordAttempt(ctx context.Context, w http.ResponseWriter, email string) error {
	for _, window := range passwordWindows {
		var hits, retry int
		err := s.db.QueryRowContext(ctx, `INSERT INTO limits(bucket,hits,expires) VALUES($1,1,now()+$2::int*interval '1 second')
    ON CONFLICT(bucket) DO UPDATE SET hits=CASE WHEN limits.expires<=now() THEN 1 ELSE least(limits.hits+1,$3::int+1) END,
    expires=CASE WHEN limits.expires<=now() THEN excluded.expires ELSE limits.expires END
    RETURNING hits,greatest(1,ceil(extract(epoch from expires-now()))::int)`, passwordBucket(email, window.seconds), window.seconds, window.attempts).Scan(&hits, &retry)
		if err != nil {
			return err
		}
		if hits > window.attempts {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			return problem{429, "Too many attempts. Try again later."}
		}
	}
	return nil
}
func clearPasswordAttempts(ctx context.Context, tx *sql.Tx, email string) error {
	for _, window := range passwordWindows {
		if _, err := tx.ExecContext(ctx, "DELETE FROM limits WHERE bucket=$1", passwordBucket(email, window.seconds)); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) hasSession(r *http.Request) bool {
	key := sessionDigest(r)
	if key == "" || s.db == nil {
		return false
	}
	var valid bool
	return s.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT FROM sessions s JOIN members m ON m.id=s.member
  WHERE digest=$1 AND expires>now() AND m.active)`, key).Scan(&valid) == nil && valid
}

// The website has two surfaces. Keep the session check on every downloads
// request, even if an older deployment left application files on disk.
func (s *server) privateWeb() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Cookie")
		var file string
		switch r.URL.Path {
		case "/robots.txt", "/signin.js", "/signin.html":
			file = r.URL.Path[1:]
		case "/":
			file = "signin.html"
			if s.hasSession(r) {
				file = "downloads.html"
			}
		case "/downloads.js", "/lifeos.svg":
			if s.hasSession(r) {
				file = r.URL.Path[1:]
			}
		}
		if file == "" {
			http.NotFound(w, r)
			return
		}
		if file == "downloads.html" {
			page, err := os.ReadFile(filepath.Join(s.web, file))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "private, no-store")
			if r.Method != http.MethodHead {
				_, _ = w.Write(withSourceNotice(withServerAddress(page, s.origin)))
			}
			return
		}
		http.ServeFile(w, r, filepath.Join(s.web, file))
	})
}

// A fragment alone cannot switch the public screen to invitation or email
// confirmation mode. Check possession of a live token without consuming it.
func (s *server) linkStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.limit(r.Context(), "link:"+s.peer(r), 20); err != nil {
		return nil, err
	}
	var in struct{ Mode, Token string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.Token) != 43 {
		return nil, missing
	}
	var query string
	switch in.Mode {
	case "join":
		query = "SELECT EXISTS(SELECT FROM links WHERE kind='invite' AND digest=$1 AND expires>now())"
	case "verify-email":
		query = "SELECT EXISTS(SELECT FROM lifeos_email_change WHERE token_hash=$1 AND expires>now())"
	default:
		return nil, missing
	}
	var valid bool
	if err := s.db.QueryRowContext(r.Context(), query, digest(in.Token)).Scan(&valid); err != nil {
		return nil, err
	}
	if !valid {
		return nil, missing
	}
	return done, nil
}

type pageVisitor struct {
	until time.Time
	hits  int
}
type pageLimiter struct {
	mu       sync.Mutex
	visitors map[string]pageVisitor
}

func (l *pageLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.visitors == nil {
		l.visitors = make(map[string]pageVisitor)
	}
	v, ok := l.visitors[ip]
	if !ok && len(l.visitors) >= 4096 {
		for key, entry := range l.visitors {
			if !entry.until.After(now) {
				delete(l.visitors, key)
			}
		}
		if len(l.visitors) >= 4096 {
			return false
		}
	}
	if !v.until.After(now) {
		v = pageVisitor{until: now.Add(time.Minute)}
	}
	v.hits++
	l.visitors[ip] = v
	return v.hits <= 90
}
func (s *server) acceptVisitor(w http.ResponseWriter, r *http.Request, l *pageLimiter) bool {
	switch r.URL.Path {
	case "/robots.txt", "/.well-known/assetlinks.json", "/api/health":
		return true
	}
	ua := strings.ToLower(r.UserAgent())
	if r.URL.Path == "/" || r.URL.Path == "/signin.js" || r.URL.Path == "/signin.html" || r.URL.Path == "/downloads.js" {
		if !strings.HasPrefix(ua, "mozilla/") && !strings.HasPrefix(ua, "opera/") {
			w.WriteHeader(http.StatusForbidden)
			return false
		}
	}
	for _, marker := range []string{"bot/", "bot;", "bot)", "googlebot", "bingbot", "gptbot", "claudebot", "duckduckbot", "applebot", "yandexbot", "semrushbot", "ahrefsbot", "bytespider", "spider", "crawler", "crawl/", "slurp", "archiver", "googleother", "google-inspectiontool", "google-extended", "adsbot", "mediapartners-google", "facebookexternalhit", "meta-external", "gpt-user", "chatgpt-user", "claude-user", "perplexity-user", "headlesschrome", "scrapy", "wget/", "python-requests", "python-urllib", "go-http-client"} {
		if strings.Contains(ua, marker) {
			w.WriteHeader(http.StatusForbidden)
			return false
		}
	}
	switch r.URL.Path {
	case "/", "/signin.html", "/signin.js", "/api/status", "/api/release", "/api/app.apk":
		if !l.allow(s.peer(r), time.Now()) {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			return false
		}
	}
	return true
}
