package backend

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	_ "github.com/jackc/pgx/v5/stdlib"
	"io"
	"lifeos/backend/academy"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/activity"
	atlaspkg "lifeos/backend/atlas"
	cinemapkg "lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	dailypkg "lifeos/backend/daily"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	financepkg "lifeos/backend/finance"
	financemodel "lifeos/backend/finance/model"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/games"
	healthpkg "lifeos/backend/health"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/home"
	householdpkg "lifeos/backend/household"
	"lifeos/backend/identity"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	journalpkg "lifeos/backend/journal"
	marketspkg "lifeos/backend/markets"
	marketsmodel "lifeos/backend/markets/model"
	mediapkg "lifeos/backend/media"
	musicpkg "lifeos/backend/music"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"lifeos/backend/narration"
	profilemodel "lifeos/backend/profile/model"
	profileservice "lifeos/backend/profile/service"
	projectspkg "lifeos/backend/projects"
	projectsmodel "lifeos/backend/projects/model"
	researchpkg "lifeos/backend/research"
	"lifeos/backend/routing"
	"lifeos/backend/serverinfo"
	shieldpkg "lifeos/backend/shield"
	"lifeos/backend/storage"
	syncdatamodel "lifeos/backend/syncdata/model"
	"lifeos/backend/system"
	toolboxpkg "lifeos/backend/toolbox"
	toolboxmodel "lifeos/backend/toolbox/model"
	"lifeos/backend/updates"
	"lifeos/backend/worklab"
	worklabmodel "lifeos/backend/worklab/model"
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
)

//go:embed sql/schema.sql
var Schema string

//go:embed sql/markets.sql
var marketsSchema string

//go:embed sql/accounts.sql
var accountsSchema string

//go:embed sql/certificates.sql
var fundedSchema string

//go:embed sql/equity.sql
var equitySchema string

//go:embed sql/cinema.sql
var cinemaSchema string

//go:embed sql/app_storage.sql
var appStorageSchema string

//go:embed sql/research.sql
var researchSchema string

//go:embed sql/music.sql
var musicSchema string

var revision = "local"

func Handler(s *platform.Server) http.Handler {
	mux := http.NewServeMux()
	narration.RegisterNarration(s, mux)
	register := func(pattern string, fn platform.Endpoint) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			data, err := fn(w, r)
			status := http.StatusOK
			if err != nil {
				status = platform.Fail(w, err)
			} else if data != nil {
				platform.SendJSON(w, status, data)
			} else {
				return
			}
			// Keep probe frequency out of app latency. Streaming handlers write
			// their own responses and are not wrapped or buffered here.
			if pattern != "GET /api/health" {
				s.Timings.Record(time.Since(started), status)
			}
		})
	}
	register("GET /api/health", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"ok": true, "revision": revision}, s.Db.PingContext(r.Context())
	})
	register("GET /api/status", s.Status)
	register("POST /api/link", platform.BindEndpoint(s, identitymodel.LinkStatus))
	mux.HandleFunc("POST /api/", func(w http.ResponseWriter, r *http.Request) { platform.Fail(w, platform.Missing) })
	for _, path := range []string{"login", "join", "setup", "logout"} {
		register("POST /api/"+path, platform.BindEndpoint(s, identity.Auth))
	}
	for _, path := range []string{"POST /api/profile", "POST /api/invites", "DELETE /api/invites/{id}", "DELETE /api/members/{id}", "POST /api/members/{id}/reset"} {
		register(path, platform.BindEndpoint(s, identity.Manage))
	}
	for _, path := range []string{"GET /api/state", "POST /api/records", "PUT /api/records/{id}", "DELETE /api/records/{id}", "POST /api/rates", "GET /api/export", "POST /api/import", "POST /api/documents", "GET /api/documents/{id}", "DELETE /api/documents/{id}"} {
		register(path, platform.BindEndpoint(s, financepkg.FinanceRequest))
	}
	marketspkg.MarketRoutes(s, register)
	financeservice.JournalRoutes(s, register)
	financeservice.CertificateRoutes(s, register)
	financeservice.EquityRoutes(s, register)
	marketspkg.ListingHistoryRoutes(s, register)
	securityRoutes(s, register)
	householdRoutes(s, register)
	identitymodel.PasskeyRoutes(s, register)
	profileservice.ProfileRoutes(s, register)
	register("POST /api/v1/whats-new", platform.BindEndpoint(s, updates.WhatsNew))
	register("POST /api/v1/library-desk", platform.BindEndpoint(s, mediapkg.LibraryDesk))
	register("POST /api/v1/client-timings", platform.BindEndpoint(s, serverinfo.ClientTimings))
	register("GET /api/v1/client-timings", platform.BindEndpoint(s, serverinfo.ClientTimings))
	register("GET /api/v1/catalog/open-food-facts", platform.BindEndpoint(s, healthmodel.LabelExtract))
	register("POST /api/v1/continue-cinema", platform.BindEndpoint(s, cinemamodel.ContinueCinema))
	cinemapkg.CinemaRoutes(s, register)
	musicpkg.MusicRoutes(s, register)
	healthpkg.HealthRoutes(s, register)
	dailypkg.DailyRoutes(s, register)
	register("POST /api/v1/inbox", platform.BindEndpoint(s, activity.Inbox))
	register("POST /api/v1/transfers", platform.BindEndpoint(s, mediapkg.TransferCenter))
	dailypkg.MindRoutes(s, register)
	storage.RegisterApp(s, register, "diary", strings.Fields("list save erase upload media discard transcribe appearance"), platform.BindApp(s, journalpkg.DiaryAPI))
	games.HobbyRoutes(s, register)
	atlaspkg.AtlasRoutes(s, register)
	toolboxpkg.ToolboxRoutes(s, register)
	researchpkg.ResearchRoutes(s, register)
	academy.LearningRoutes(s, register)
	storage.RegisterApp(s, register, "projects", projectsmodel.ProjectActions, projectspkg.ProjectsWorkspace)
	storage.RegisterApp(s, register, "forecasts", marketsmodel.ForecastActions, marketsmodel.ForecastsWorkspace)
	storage.RegisterApp(s, register, "careers", []string{"workspace", "submit", "save", "document", "bank", "negotiation", "incubate", "summary", "checkpoint", "review-coach"}, platform.BindApp(s, worklab.CareerWithFeedback))
	storage.RegisterApp(s, register, "markets", []string{"studio", "catalog", "watch", "study", "experiments", "experiment", "sources", "history-request", "decisions", "position"}, worklab.MarketsWorkspace)
	storage.RegisterApp(s, register, "mesh", []string{"status", "network", "depart", "join", "leave", "request", "accept", "remove"}, shieldpkg.MeshAPI)
	storage.RegisterApp(s, register, "shield", []string{"status", "invite", "enroll", "rename", "profile", "revoke", "rule", "lookup", "retention", "summary", "rotate", "source", "trace"}, shieldpkg.ShieldAPI)
	marketspkg.BackfillRoutes(s, register)
	register("GET /api/v1/finance/performance", platform.BindEndpoint(s, marketspkg.MarketRequest))
	register("GET /api/v1/finance/alerts", platform.BindEndpoint(s, activity.Alerts))
	register("PUT /api/v1/finance/alerts/{id}", platform.BindEndpoint(s, activity.Alerts))
	register("DELETE /api/v1/finance/alerts/{id}", platform.BindEndpoint(s, activity.Alerts))
	register("GET /api/v1/finance/holdings/{id}/prices", platform.BindEndpoint(s, financeservice.HoldingPriceRequest))
	register("POST /api/v1/finance/holdings/{id}/prices", platform.BindEndpoint(s, financeservice.HoldingPriceRequest))
	register("PUT /api/v1/finance/schedules/{id}/next", platform.BindEndpoint(s, financepkg.FinanceRequest))
	register("GET /api/v1/finance/schedules/{id}/calendar", platform.BindEndpoint(s, dailymodel.ScheduleCalendar))
	register("PUT /api/v1/finance/accounts/{id}/archive", platform.BindEndpoint(s, financepkg.FinanceRequest))
	register("GET /api/v1/finance/budgets", platform.BindEndpoint(s, financepkg.FinanceRequest))
	register("POST /api/v1/finance/plans", platform.BindEndpoint(s, financeservice.PlanRequest))
	register("POST /api/v1/finance/plans/status", platform.BindEndpoint(s, financeservice.PlanRequest))
	register("POST /api/documents/{id}/replace", platform.BindEndpoint(s, financepkg.UploadRequest))
	register("POST /api/v1/finance/statement-ocr", platform.BindEndpoint(s, financepkg.UploadRequest))
	register("PUT /api/documents/{id}/review", platform.BindEndpoint(s, financeservice.ReviewReceipt))
	mux.HandleFunc("GET /api/v1/daily/extension.zip", platform.BindHandler(s, dailyExtension))
	mux.HandleFunc("GET /api/v1/daily/extension-version", companionVersion)
	mux.HandleFunc("GET /api/v1/catalog/label/{code}/{picture}", platform.BindHandler(s, healthmodel.ProductArt))
	mux.HandleFunc("GET /api/v1/content/{pack}", platform.BindHandler(s, updates.ContentPack))
	mux.HandleFunc("GET /api/release", platform.BindHandler(s, release))
	mux.HandleFunc("GET /api/app.apk", platform.BindHandler(s, release))
	mux.HandleFunc("GET /api/v1/windows/release", func(w http.ResponseWriter, r *http.Request) {
		if !s.HasSession(r) {
			platform.Fail(w, platform.Unauthenticated)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if files, _ := releaseFiles(s, w, r); files != nil {
			http.ServeFile(w, r, filepath.Join(files.Releases, "windows.json"))
		}
	})
	mux.HandleFunc("GET /api/v1/windows", func(w http.ResponseWriter, r *http.Request) {
		if !s.HasSession(r) {
			platform.Fail(w, platform.Unauthenticated)
			return
		}
		if files, _ := releaseFiles(s, w, r); files != nil {
			updates.WindowsInstaller(files, w, r)
		}
	})
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { platform.Fail(w, platform.Missing) })
	mux.Handle("GET /", privateWeb(s))
	var publicReads identitymodel.PageLimiter
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// This is a private household service. Apply to HTML, files, errors and APIs.
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet, noimageindex")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("X-Request-ID", platform.RandomID())
		}
		h.Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(self), geolocation=(), microphone=(self)")
		h.Set("Cache-Control", "no-store")
		if s.Secure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if !identitymodel.AcceptVisitor(s, w, r, &publicReads) {
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if origin := r.Header.Get("Origin"); r.Header.Get("X-Ledger") != "1" || (!dailymodel.DailyExtensionRequest(r) && ((origin != "" && origin != s.Origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site")) {
				platform.Fail(w, platform.Forbidden)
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
				limit = cinemamodel.CinemaChunk
			} else if strings.HasPrefix(r.URL.Path, "/api/v1/music/") || strings.HasPrefix(r.URL.Path, "/api/v1/health/") || strings.HasPrefix(r.URL.Path, "/api/v1/daily/") || strings.HasPrefix(r.URL.Path, "/api/v1/atlas/") || strings.HasPrefix(r.URL.Path, "/api/v1/toolbox/") || strings.HasPrefix(r.URL.Path, "/api/v1/research/") || strings.HasPrefix(r.URL.Path, "/api/v1/learning/") {
				limit = 2 << 20
			} else if strings.HasSuffix(r.URL.Path, "/package") {
				limit = 1 << 20
			} else if r.URL.Path == "/api/v1/cinema/transfers" || r.URL.Path == cinemamodel.CinemaRoot+"youtube" {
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

func release(s *platform.Server, w http.ResponseWriter, r *http.Request) {
	s, channel := releaseFiles(s, w, r)
	if s == nil {
		return
	}
	name := "release.json"
	if r.URL.Path == "/api/app.apk" {
		if r.URL.Query().Has("abi") {
			updates.AndroidABI(s, w, r)
			return
		}
		if r.URL.Query().Has("blocks") {
			updates.AndroidBlocks(s, w, r)
			return
		}
		name = "app.apk"
		w.Header().Set("Content-Disposition", `attachment; filename="LifeOS.apk"`)
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	} else {
		releaseInfo(s, w, channel)
		return
	}
	http.ServeFile(&updates.ReleaseWriter{ResponseWriter: w}, r, filepath.Join(s.Releases, name))
}

// The server, isolated backup rehearsal and CI all use this exact ordered plan.
func migrationPlan() []string {
	return []string{
		"SELECT pg_advisory_xact_lock(42951081)",
		strings.Join([]string{Schema, marketsSchema, journalSchema, accountsSchema, financemodel.ReceiptsSchema, fundedSchema, equitySchema, snapshotsSchema, financemodel.HoldingPriceSchema, marketsmodel.ListingHistorySchema, activity.AlertSchema, platform.SecuritySchema, marketsmodel.BackfillSchema, householdpkg.HouseholdSchema, identitymodel.PasskeySchema, profilemodel.ProfileSchema, cinemaSchema, cinemamodel.CinemaAnalysisSchema, appStorageSchema, activity.InboxSchema, musicSchema, games.HobbySchema, researchSchema}, "\n"),
		routing.PauseSchedules + " AND owner IN (SELECT id FROM members WHERE NOT active)",
		retire254,
		academymodel.RetireAcademyArticles,
	}
}

func MigrationScript() string {
	return "BEGIN;\n" + strings.Join(migrationPlan(), "\n;\n") + ";\nCOMMIT;\n"
}

func Migrate(db *sql.DB) error {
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
	if err = system.PruneGameLog(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Run starts the service or prints the requested migration script.
func Run(commit, repository string) {
	revision, publishedRepository = commit, repository
	if len(os.Args) == 2 && os.Args[1] == "migration-sql" {
		if _, err := io.WriteString(os.Stdout, MigrationScript()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := marketsmodel.ConfigureCalendar(os.Getenv("LEDGER_EXCHANGE_SESSIONS")); err != nil {
		log.Fatal("Invalid exchange calendar")
	}
	origin := strings.TrimRight(platform.Env("PUBLIC_URL", "http://localhost:8080"), "/")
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
		if err = identitymodel.ResetCommand(db, os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err = Migrate(db); err != nil {
		log.Fatalf("database unavailable or migration failed: %T", err)
	}
	zone, err := time.LoadLocation(platform.Env("LIFEOS_TIMEZONE", platform.Env("LEDGER_TIMEZONE", "Africa/Cairo")))
	if err != nil {
		log.Fatal("Invalid LEDGER_TIMEZONE")
	}
	s := &platform.Server{StockWake: make(chan struct{}, 1), Initialized: make(chan struct{}, 1), Db: db, Zone: zone, Origin: origin, Secure: u.Scheme == "https", SetupKey: os.Getenv("SETUP_KEY"), Web: platform.Env("WEB_DIR", "web"), Releases: platform.Env("RELEASE_DIR", "releases"), PasswordSlots: make(chan struct{}, 3), ScanSlots: make(chan struct{}, 2)}
	var fresh bool
	if err = db.QueryRow(platform.FreshInstall).Scan(&fresh); err != nil {
		log.Fatal("Could not read instance status")
	}
	if fresh && !local && len(s.SetupKey) < 24 {
		log.Fatal("Provide SETUP_KEY of at least 24 characters to initialize this public instance")
	}
	addr := "127.0.0.1:8080"
	if !local {
		addr = ":8080"
	}
	srv := http.Server{Addr: platform.Env("LISTEN_ADDR", addr), Handler: Handler(s), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go routing.Background(s, ctx)
	go syncdatamodel.SnapshotWorker(s, ctx)
	go marketsmodel.BackfillWorker(s, ctx)
	go profilemodel.MailWorker(s, ctx)
	go toolboxmodel.ToolboxWorker(s, ctx)
	go dailysessions.DailyWorker(s, ctx)
	go dailyrecords.CalendarWorker(s, ctx)
	go marketsmodel.DigitalWorker(s, ctx)
	go musicservice.PodcastWorker(s, ctx)
	go musicpkg.MusicMatchWorker(s, ctx)
	go musicmodel.PulseWorker(s, ctx)
	go syncdatamodel.ExpireRecovery(s, ctx)
	go home.CoachWorker(s, ctx)
	go healthmodel.FoodWorker(s, ctx)
	go cinemapkg.CinemaCaptionWorker(s, ctx)
	go cinemapkg.CinemaAnalysisWorker(s, ctx)
	go cinemamodel.PrivateFrameWorker(s, ctx)
	go shieldpkg.ShieldWorker(s, ctx)
	go musicservice.RadioWorker(s, ctx)
	go games.HobbyWorker(s, ctx)
	go academymodel.StudyWorker(s, ctx)
	go journalpkg.DiaryWorker(s, ctx)
	go worklabmodel.CareerWorker(s, ctx)
	if os.Getenv("LIFEOS_TRANSMISSION_ENABLED") == "1" {
		go cinemapkg.WatchCinemaCompletion(ctx)
		go cinemapkg.ImportCinemaTransfers(s, ctx)
	}
	go mediapkg.YoutubeWorker(s, ctx) // Runs independent direct and YouTube lanes.
	if cinemamodel.CinemaWorkerEnabled() {
		go cinemamodel.CinemaWorker(s, ctx)
	}
	if musicmodel.AudioEncoderAvailable() {
		go musicmodel.MusicWorker(s, ctx)
	}
	if os.Getenv("LEDGER_STOCKS_DISABLED") != "1" {
		go marketspkg.StockWorker(s, ctx)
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
	if err = srv.Serve(serverinfo.MeteredListener{Listener: ln, Traffic: &s.Traffic}); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
