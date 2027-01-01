package platform

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgconn"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

type Server struct {
	CinemaProbes                    cinemaProbeCache                  `json:"-"`
	CatalogRead                     CatalogReader                     `json:"-"`
	Wires                           morseHub                          `json:"-"`
	Traffic                         ServiceTraffic                    `json:"-"`
	Timings                         ResponseTimings                   `json:"-"`
	Deliver                         func(string, string, string) bool `json:"-"`
	Db                              *sql.DB                           `json:"-"`
	Origin, SetupKey, Web, Releases string                            `json:"-"`
	Secure                          bool                              `json:"-"`
	Zone                            *time.Location                    `json:"-"`
	PasswordSlots, ScanSlots        chan struct{}                     `json:"-"`
	Initialized, StockWake          chan struct{}                     `json:"-"`
}

type Problem struct {
	Code int    `json:"-"`
	Text string `json:"-"`
}

func (p Problem) Error() string { return p.Text }

func Bad(s string) error { return Problem{400, s} }

var Forbidden = Problem{403, "Access denied"}

var Missing = Problem{404, "Not found"}

var Unauthenticated = Problem{401, "Sign in to continue"}

var Done = map[string]bool{"ok": true}

func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func RandomID() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func Digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func Decode(r *http.Request, dst any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return Bad("Check the submitted fields")
	}
	return nil
}

func SendJSON(w http.ResponseWriter, status int, obj any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if json.NewEncoder(w).Encode(obj) != nil {
		log.Print("response interrupted")
	}
}

func Fail(w http.ResponseWriter, err error) int {
	p := Problem{500, "Could not complete that request"}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "PJT01" {
		p = Problem{409, "Posted entries must be reversed in the journal"}
	} else if errors.As(err, &pg) && pg.Code == "PLA01" {
		p = Problem{403, "Restricted members may change only private entries"}
	} else if errors.As(err, &pg) && pg.Code == "23505" {
		p = Problem{409, "Already registered or in use"}
	} else if !errors.As(err, &p) {
		if errors.Is(err, sql.ErrNoRows) {
			p = Missing
		} else {
			log.Printf("request error %T", err)
		}
	}
	code := map[int]string{400: "invalid_input", 401: "session_required", 403: "access_denied", 404: "not_found", 409: "conflict", 413: "quota_exceeded", 415: "unsupported_type", 423: "locked", 428: "verification_required", 429: "too_many_attempts", 502: "upstream_error", 503: "unavailable"}[p.Code]
	if code == "" {
		code = "request_failed"
	}
	if p.Code == 429 && w.Header().Get("Retry-After") == "" {
		retry := "60"
		if p == requestLimited {
			retry = "600"
		}
		w.Header().Set("Retry-After", retry)
	}
	SendJSON(w, p.Code, map[string]string{"error": p.Text, "code": code, "requestId": w.Header().Get("X-Request-ID")})
	return p.Code
}

type Endpoint func(http.ResponseWriter, *http.Request) (any, error)
