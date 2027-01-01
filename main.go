package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed schema.sql
var schema string

//go:embed markets.sql
var marketsSchema string

//go:embed accounts.sql
var accountsSchema string

//go:embed certificates.sql
var fundedSchema string

//go:embed equity.sql
var equitySchema string

//go:embed cinema.sql
var cinemaSchema string

//go:embed app_storage.sql
var appStorageSchema string

//go:embed research.sql
var researchSchema string

//go:embed music.sql
var musicSchema string
var revision = "local"

type server struct {
	cinemaProbes                    cinemaProbeCache
	catalogRead                     catalogReader
	wires                           morseHub
	traffic                         serviceTraffic
	timings                         responseTimings
	deliver                         func(string, string, string) bool
	db                              *sql.DB
	origin, setupKey, web, releases string
	secure                          bool
	zone                            *time.Location
	passwordSlots, scanSlots        chan struct{}
	initialized, stockWake          chan struct{}
}
type problem struct {
	code int
	text string
}

func (p problem) Error() string { return p.text }
func bad(s string) error        { return problem{400, s} }

var forbidden = problem{403, "Access denied"}
var missing = problem{404, "Not found"}
var unauthenticated = problem{401, "Sign in to continue"}
var done = map[string]bool{"ok": true}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func randomID() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func decode(r *http.Request, dst any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return bad("Check the submitted fields")
	}
	return nil
}
func sendJSON(w http.ResponseWriter, status int, obj any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if json.NewEncoder(w).Encode(obj) != nil {
		log.Print("response interrupted")
	}
}
func fail(w http.ResponseWriter, err error) int {
	p := problem{500, "Could not complete that request"}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "PJT01" {
		p = problem{409, "Posted entries must be reversed in the journal"}
	} else if errors.As(err, &pg) && pg.Code == "PLA01" {
		p = problem{403, "Restricted members may change only private entries"}
	} else if errors.As(err, &pg) && pg.Code == "23505" {
		p = problem{409, "Already registered or in use"}
	} else if !errors.As(err, &p) {
		if errors.Is(err, sql.ErrNoRows) {
			p = missing
		} else {
			log.Printf("request error %T", err)
		}
	}
	code := map[int]string{400: "invalid_input", 401: "session_required", 403: "access_denied", 404: "not_found", 409: "conflict", 413: "quota_exceeded", 415: "unsupported_type", 423: "locked", 428: "verification_required", 429: "too_many_attempts", 502: "upstream_error", 503: "unavailable"}[p.code]
	if code == "" {
		code = "request_failed"
	}
	if p.code == 429 && w.Header().Get("Retry-After") == "" {
		retry := "60"
		if p == requestLimited {
			retry = "600"
		}
		w.Header().Set("Retry-After", retry)
	}
	sendJSON(w, p.code, map[string]string{"error": p.text, "code": code, "requestId": w.Header().Get("X-Request-ID")})
	return p.code
}

type endpoint func(http.ResponseWriter, *http.Request) (any, error)

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	s.registerNarration(mux)
	register := func(pattern string, fn endpoint) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			data, err := fn(w, r)
			status := http.StatusOK
			if err != nil {
				status = fail(w, err)
			} else if data != nil {
				sendJSON(w, status, data)
			} else {
				return
			}
			// Keep probe frequency out of app latency. Streaming handlers write
			// their own responses and are not wrapped or buffered here.
			if pattern != "GET /api/health" {
				s.timings.record(time.Since(started), status)
			}
		})
	}
	register("GET /api/health", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"ok": true, "revision": revision}, s.db.PingContext(r.Context())
	})
	register("GET /api/status", s.status)
	register("POST /api/link", s.linkStatus)
	mux.HandleFunc("POST /api/", func(w http.ResponseWriter, r *http.Request) { fail(w, missing) })
	for _, path := range []string{"login", "join", "setup", "logout"} {
		register("POST /api/"+path, s.auth)
	}
	for _, path := range []string{"POST /api/profile", "POST /api/invites", "DELETE /api/invites/{id}", "DELETE /api/members/{id}", "POST /api/members/{id}/reset"} {
		register(path, s.manage)
	}
	for _, path := range []string{"GET /api/state", "POST /api/records", "PUT /api/records/{id}", "DELETE /api/records/{id}", "POST /api/rates", "GET /api/export", "POST /api/import", "POST /api/documents", "GET /api/documents/{id}", "DELETE /api/documents/{id}"} {
		register(path, s.financeRequest)
	}
	s.marketRoutes(register)
	s.journalRoutes(register)
	s.certificateRoutes(register)
	s.equityRoutes(register)
	s.listingHistoryRoutes(register)
	s.securityRoutes(register)
	s.householdRoutes(register)
	s.passkeyRoutes(register)
	s.profileRoutes(register)
	register("POST /api/v1/whats-new", s.whatsNew)
	register("POST /api/v1/library-desk", s.libraryDesk)
	register("POST /api/v1/client-timings", s.clientTimings)
	register("GET /api/v1/client-timings", s.clientTimings)
	register("GET /api/v1/catalog/open-food-facts", s.labelExtract)
	register("POST /api/v1/continue-cinema", s.continueCinema)
	s.cinemaRoutes(register)
	s.musicRoutes(register)
	s.healthRoutes(register)
	s.dailyRoutes(register)
	register("POST /api/v1/inbox", s.inbox)
	register("POST /api/v1/transfers", s.transferCenter)
	s.mindRoutes(register)
	s.registerApp(register, "diary", strings.Fields("list save erase upload media discard transcribe appearance"), s.diaryAPI)
	s.hobbyRoutes(register)
	s.atlasRoutes(register)
	s.toolboxRoutes(register)
	s.researchRoutes(register)
	s.learningRoutes(register)
	s.registerApp(register, "projects", projectActions, projectsWorkspace)
	s.registerApp(register, "forecasts", forecastActions, forecastsWorkspace)
	s.registerApp(register, "careers", []string{"workspace", "submit", "save", "document", "bank", "negotiation", "incubate", "summary", "checkpoint", "review-coach"}, s.careerWithFeedback)
	s.registerApp(register, "markets", []string{"studio", "catalog", "watch", "study", "experiments", "experiment", "sources", "history-request", "decisions", "position"}, marketsWorkspace)
	s.registerApp(register, "mesh", []string{"status", "network", "depart", "join", "leave", "request", "accept", "remove"}, meshAPI)
	s.registerApp(register, "shield", []string{"status", "invite", "enroll", "rename", "profile", "revoke", "rule", "lookup", "retention", "summary", "rotate", "source", "trace"}, shieldAPI)
	s.backfillRoutes(register)
	register("GET /api/v1/finance/performance", s.marketRequest)
	register("GET /api/v1/finance/alerts", s.alerts)
	register("PUT /api/v1/finance/alerts/{id}", s.alerts)
	register("DELETE /api/v1/finance/alerts/{id}", s.alerts)
	register("GET /api/v1/finance/holdings/{id}/prices", s.holdingPriceRequest)
	register("POST /api/v1/finance/holdings/{id}/prices", s.holdingPriceRequest)
	register("PUT /api/v1/finance/schedules/{id}/next", s.financeRequest)
	register("GET /api/v1/finance/schedules/{id}/calendar", s.scheduleCalendar)
	register("PUT /api/v1/finance/accounts/{id}/archive", s.financeRequest)
	register("GET /api/v1/finance/budgets", s.financeRequest)
	register("POST /api/v1/finance/plans", s.planRequest)
	register("POST /api/v1/finance/plans/status", s.planRequest)
	register("POST /api/documents/{id}/replace", s.uploadRequest)
	register("POST /api/v1/finance/statement-ocr", s.uploadRequest)
	register("PUT /api/documents/{id}/review", s.reviewReceipt)
	mux.HandleFunc("GET /api/v1/daily/extension.zip", s.dailyExtension)
	mux.HandleFunc("GET /api/v1/daily/extension-version", companionVersion)
	mux.HandleFunc("GET /api/v1/catalog/label/{code}/{picture}", s.productArt)
	mux.HandleFunc("GET /api/v1/content/{pack}", s.contentPack)
	mux.HandleFunc("GET /api/release", s.release)
	mux.HandleFunc("GET /api/app.apk", s.release)
	mux.HandleFunc("GET /api/v1/windows/release", func(w http.ResponseWriter, r *http.Request) {
		if !s.hasSession(r) {
			fail(w, unauthenticated)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if files, _ := s.releaseFiles(w, r); files != nil {
			http.ServeFile(w, r, filepath.Join(files.releases, "windows.json"))
		}
	})
	mux.HandleFunc("GET /api/v1/windows", func(w http.ResponseWriter, r *http.Request) {
		if !s.hasSession(r) {
			fail(w, unauthenticated)
			return
		}
		if files, _ := s.releaseFiles(w, r); files != nil {
			files.windowsInstaller(w, r)
		}
	})
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { fail(w, missing) })
	mux.Handle("GET /", s.privateWeb())
	var publicReads pageLimiter
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// This is a private household service. Apply to HTML, files, errors and APIs.
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet, noimageindex")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("X-Request-ID", randomID())
		}
		h.Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(self), geolocation=(), microphone=(self)")
		h.Set("Cache-Control", "no-store")
		if s.secure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if !s.acceptVisitor(w, r, &publicReads) {
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if origin := r.Header.Get("Origin"); r.Header.Get("X-Ledger") != "1" || (!dailyExtensionRequest(r) && ((origin != "" && origin != s.origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site")) {
				fail(w, forbidden)
				return
			}
			limit := int64(65536)
			docPath := strings.HasPrefix(r.URL.Path, "/api/documents/")
			if r.URL.Path == "/api/v1/diary/upload" {
				limit = 34 << 20
			} else if r.URL.Path == "/api/v1/markets/study" || r.URL.Path == "/api/v1/diary/save" {
				limit = 1 << 20
			} else if r.URL.Path == "/api/v1/mind-journal/save" || r.URL.Path == "/api/v1/projects/attachment" {
				limit = 8 << 20
			} else if r.URL.Path == "/api/v1/health/photo-add" || r.URL.Path == "/api/v1/health/recognize" || r.URL.Path == "/api/v1/health/scan" || r.URL.Path == "/api/documents" || r.URL.Path == "/api/import" ||
				(docPath && strings.HasSuffix(r.URL.Path, "/replace")) ||
				r.URL.Path == "/api/v1/finance/statement-ocr" ||
				(strings.HasPrefix(r.URL.Path, "/api/v1/finance/instruments/") && strings.HasSuffix(r.URL.Path, "/import")) {
				limit = 11 << 20
			} else if r.URL.Path == "/api/v1/cinema/collection" || r.URL.Path == "/api/v1/cinema/layout" {
				// Base64 photo and the ordered IDs in a single atomic edit.
				limit = 15 << 20
			} else if r.URL.Path == "/api/v1/careers/document" {
				limit = 2 << 20
			} else if r.URL.Path == "/api/v1/cinema/chunk" {
				limit = cinemaChunk
			} else if strings.HasPrefix(r.URL.Path, "/api/v1/music/") || strings.HasPrefix(r.URL.Path, "/api/v1/health/") || strings.HasPrefix(r.URL.Path, "/api/v1/daily/") || strings.HasPrefix(r.URL.Path, "/api/v1/atlas/") || strings.HasPrefix(r.URL.Path, "/api/v1/toolbox/") || strings.HasPrefix(r.URL.Path, "/api/v1/research/") || strings.HasPrefix(r.URL.Path, "/api/v1/learning/") {
				limit = 2 << 20
			} else if strings.HasSuffix(r.URL.Path, "/package") {
				limit = 1 << 20
			} else if r.URL.Path == "/api/v1/cinema/transfers" || r.URL.Path == cinemaRoot+"youtube" {
				limit = 2 << 20
			} else if r.URL.Path == "/api/v1/profile/avatar" {
				limit = 3 << 20
			} else if docPath && strings.HasSuffix(r.URL.Path, "/review") {
				limit = 256 << 10
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *server) release(w http.ResponseWriter, r *http.Request) {
	s, channel := s.releaseFiles(w, r)
	if s == nil {
		return
	}
	name := "release.json"
	if r.URL.Path == "/api/app.apk" {
		if r.URL.Query().Has("abi") {
			s.androidABI(w, r)
			return
		}
		if r.URL.Query().Has("blocks") {
			s.androidBlocks(w, r)
			return
		}
		name = "app.apk"
		w.Header().Set("Content-Disposition", `attachment; filename="LifeOS.apk"`)
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	} else {
		s.releaseInfo(w, channel)
		return
	}
	http.ServeFile(&releaseWriter{ResponseWriter: w}, r, filepath.Join(s.releases, name))
}

// The server, isolated backup rehearsal and CI all use this exact ordered plan.
func migrationPlan() []string {
	return []string{
		"SELECT pg_advisory_xact_lock(42951081)",
		strings.Join([]string{schema, marketsSchema, journalSchema, accountsSchema, receiptsSchema, fundedSchema, equitySchema, snapshotsSchema, holdingPriceSchema, listingHistorySchema, alertSchema, securitySchema, backfillSchema, householdSchema, passkeySchema, profileSchema, cinemaSchema, cinemaAnalysisSchema, appStorageSchema, inboxSchema, musicSchema, hobbySchema, researchSchema}, "\n"),
		pauseSchedules + " AND owner IN (SELECT id FROM members WHERE NOT active)",
		retire254,
		retireAcademyArticles,
	}
}

func migrationScript() string {
	return "BEGIN;\n" + strings.Join(migrationPlan(), "\n;\n") + ";\nCOMMIT;\n"
}

func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, step := range migrationPlan() {
		if _, err = tx.Exec(step); err != nil {
			return err
		}
	}
	if err = pruneGameLog(tx); err != nil {
		return err
	}
	return tx.Commit()
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "migration-sql" {
		if _, err := io.WriteString(os.Stdout, migrationScript()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := configureCalendar(os.Getenv("LEDGER_EXCHANGE_SESSIONS")); err != nil {
		log.Fatal("Invalid exchange calendar")
	}
	origin := strings.TrimRight(env("PUBLIC_URL", "http://localhost:8080"), "/")
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		log.Fatal("Invalid PUBLIC_URL")
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		log.Fatal("PUBLIC_URL requires HTTPS")
	}
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("Invalid database configuration")
	}
	defer db.Close()
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(6)
	if len(os.Args) > 1 {
		if err = resetCommand(db, os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err = migrate(db); err != nil {
		log.Fatalf("database unavailable or migration failed: %T", err)
	}
	zone, err := time.LoadLocation(env("LIFEOS_TIMEZONE", env("LEDGER_TIMEZONE", "Africa/Cairo")))
	if err != nil {
		log.Fatal("Invalid LEDGER_TIMEZONE")
	}
	s := &server{stockWake: make(chan struct{}, 1), initialized: make(chan struct{}, 1), db: db, zone: zone, origin: origin, secure: u.Scheme == "https", setupKey: os.Getenv("SETUP_KEY"), web: env("WEB_DIR", "portal"), releases: env("RELEASE_DIR", "releases"), passwordSlots: make(chan struct{}, 3), scanSlots: make(chan struct{}, 2)}
	var fresh bool
	if err = db.QueryRow(freshInstall).Scan(&fresh); err != nil {
		log.Fatal("Could not read instance status")
	}
	if fresh && !local && len(s.setupKey) < 24 {
		log.Fatal("Provide SETUP_KEY of at least 24 characters to initialize this public instance")
	}
	addr := "127.0.0.1:8080"
	if !local {
		addr = ":8080"
	}
	srv := http.Server{Addr: env("LISTEN_ADDR", addr), Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go s.background(ctx)
	go s.snapshotWorker(ctx)
	go s.backfillWorker(ctx)
	go s.mailWorker(ctx)
	go s.toolboxWorker(ctx)
	go s.dailyWorker(ctx)
	go s.calendarWorker(ctx)
	go s.digitalWorker(ctx)
	go s.podcastWorker(ctx)
	go s.musicMatchWorker(ctx)
	go s.pulseWorker(ctx)
	go s.expireRecovery(ctx)
	go s.coachWorker(ctx)
	go s.foodWorker(ctx)
	go s.cinemaCaptionWorker(ctx)
	go s.cinemaAnalysisWorker(ctx)
	go s.privateFrameWorker(ctx)
	go s.shieldWorker(ctx)
	go s.radioWorker(ctx)
	go s.hobbyWorker(ctx)
	go s.studyWorker(ctx)
	go s.diaryWorker(ctx)
	go s.careerWorker(ctx)
	if os.Getenv("LIFEOS_TRANSMISSION_ENABLED") == "1" {
		go watchCinemaCompletion(ctx)
		go s.importCinemaTransfers(ctx)
	}
	go s.youtubeWorker(ctx) // Runs independent direct and YouTube lanes.
	if cinemaWorkerEnabled() {
		go s.cinemaWorker(ctx)
	}
	if audioEncoderAvailable() {
		go s.musicWorker(ctx)
	}
	if os.Getenv("LEDGER_STOCKS_DISABLED") != "1" {
		go s.stockWorker(ctx)
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	log.Printf("LifeOS %s ready", revision)
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		log.Fatal(err)
	}
	if err = srv.Serve(meteredListener{ln, &s.traffic}); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
