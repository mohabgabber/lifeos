package model

import (
	"context"
	"database/sql"
	"lifeos/backend/internal/platform"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Only a configured reverse proxy may supply the client address. Collapse
// IPv6 hosts in the same /64 so privacy addresses share an attempt budget.
func Peer(s *platform.Server, r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap()
	if s.Secure {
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

var PasswordWindows = []struct {
	Attempts, Seconds int `json:"-"`
}{{5, 600}, {10, 3600}, {15, 86400}}

func PasswordBucket(email string, seconds int) string {
	return platform.Digest("password:" + strconv.Itoa(seconds) + ":" + email)
}

// Reserve a slot before any account lookup or Argon2 work. PostgreSQL
// serializes concurrent attempts across replicas. Rejected requests never
// extend an existing lock. A completed login clears this account's counters.
func PasswordAttempt(s *platform.Server, ctx context.Context, w http.ResponseWriter, email string) error {
	for _, window := range PasswordWindows {
		var hits, retry int
		err := s.Db.QueryRowContext(ctx, `INSERT INTO limits(bucket,hits,expires) VALUES($1,1,now()+$2::int*interval '1 second')
    ON CONFLICT(bucket) DO UPDATE SET hits=CASE WHEN limits.expires<=now() THEN 1 ELSE least(limits.hits+1,$3::int+1) END,
    expires=CASE WHEN limits.expires<=now() THEN excluded.expires ELSE limits.expires END
    RETURNING hits,greatest(1,ceil(extract(epoch from expires-now()))::int)`, PasswordBucket(email, window.Seconds), window.Seconds, window.Attempts).Scan(&hits, &retry)
		if err != nil {
			return err
		}
		if hits > window.Attempts {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			return platform.Problem{Code: 429, Text: "Too many attempts. Try again later."}
		}
	}
	return nil
}

func ClearPasswordAttempts(ctx context.Context, tx *sql.Tx, email string) error {
	for _, window := range PasswordWindows {
		if _, err := tx.ExecContext(ctx, "DELETE FROM limits WHERE bucket=$1", PasswordBucket(email, window.Seconds)); err != nil {
			return err
		}
	}
	return nil
}

// A fragment alone cannot switch the public screen to invitation or email
// confirmation mode. Check possession of a live token without consuming it.
func LinkStatus(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.Limit(r.Context(), "link:"+Peer(s, r), 20); err != nil {
		return nil, err
	}
	var in struct{ Mode, Token string }
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.Token) != 43 {
		return nil, platform.Missing
	}
	var query string
	switch in.Mode {
	case "join":
		query = "SELECT EXISTS(SELECT FROM links WHERE kind='invite' AND digest=$1 AND expires>now())"
	case "verify-email":
		query = "SELECT EXISTS(SELECT FROM lifeos_email_change WHERE token_hash=$1 AND expires>now())"
	default:
		return nil, platform.Missing
	}
	var valid bool
	if err := s.Db.QueryRowContext(r.Context(), query, platform.Digest(in.Token)).Scan(&valid); err != nil {
		return nil, err
	}
	if !valid {
		return nil, platform.Missing
	}
	return platform.Done, nil
}

type pageVisitor struct {
	until time.Time
	hits  int
}

type PageLimiter struct {
	mu       sync.Mutex
	visitors map[string]pageVisitor
}

func (l *PageLimiter) allow(ip string, now time.Time) bool {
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

func AcceptVisitor(s *platform.Server, w http.ResponseWriter, r *http.Request, l *PageLimiter) bool {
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
		if !l.allow(Peer(s, r), time.Now()) {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			return false
		}
	}
	return true
}
