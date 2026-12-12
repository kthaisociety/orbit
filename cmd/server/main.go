package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/kthaisociety/orbit/frontend"
	"github.com/kthaisociety/orbit/internal/access"
	"github.com/kthaisociety/orbit/internal/auth"
	"github.com/kthaisociety/orbit/internal/config"
	"github.com/kthaisociety/orbit/internal/database"
	"github.com/kthaisociety/orbit/internal/handlers"
	"github.com/kthaisociety/orbit/internal/lumaservice"
	"github.com/kthaisociety/orbit/internal/tagging"
	"github.com/kthaisociety/orbit/internal/tagsync"
)

func main() {
	// Best effort: in a container the variables are set directly and there's no .env.
	_ = godotenv.Load()

	cfg := config.Load()
	if len(os.Args) > 1 {
		os.Exit(command(cfg, os.Args[1], os.Args[2:]))
	}
	if err := cfg.Validate(); err != nil {
		log.Fatal(err)
	}
	for _, name := range cfg.LegacyAccessVariables {
		log.Printf("WARNING: %s is set but grants nothing: access is managed on the Access page (docs/adr/0009); remove it", name)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		log.Fatal(err)
	}

	// The dev user only locally: config.Validate enforces it.
	var guard *auth.Guard
	var oidc *auth.OIDC
	if cfg.OIDCEnabled() {
		key, err := cfg.SessionKey()
		if err != nil {
			log.Fatal(err)
		}
		oidcCfg := auth.OIDCConfig{
			Provider: cfg.OIDCProvider, Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret,
			Key: key, PublicURL: cfg.PublicURL, HostedDomain: cfg.HostedDomain(),
		}
		sessions, err := auth.NewSessions(db, cfg.PublicURL, key, oidcCfg.SessionKey())
		if err != nil {
			log.Fatal(err)
		}
		guard = auth.NewGuard(sessions, cfg.SignInDomain)
		oidc = auth.NewOIDC(oidcCfg)
		log.Printf("sign-in with %s (%s, %s)", cfg.OIDCProvider, cfg.OIDCIssuer, cfg.AppEnv)
	} else {
		dev := cfg.DevUser()
		guard = auth.NewDevGuard(dev, auth.NewDirectory(db), cfg.SignInDomain)
		if dev != nil {
			log.Printf("WARNING: local development: every request is signed in as dev user %s (docs/pcr/0006)", dev.Email)
		} else {
			log.Printf("local development without sign-in: the API refuses every request but health")
		}
	}

	// Only apply mode gets the write secret, so a dry-run Orbit can't write even by mistake.
	luma := lumaservice.New(cfg.LumaServiceURL, cfg.LumaServiceSecret)
	taxonomy, err := tagging.Load()
	if err != nil {
		log.Fatal(err)
	}
	var writer tagsync.Writer
	if cfg.SyncMode == tagsync.ModeApply {
		writer = luma.WithWriteSecret(cfg.LumaServiceWriteSecret)
	}
	host, _ := os.Hostname()
	instance := fmt.Sprintf("%s-%d-%d", host, os.Getpid(), time.Now().UnixNano())
	runner := tagsync.NewRunner(ctx, tagsync.NewStore(db, instance), taxonomy, luma, writer,
		tagsync.Config{Mode: cfg.SyncMode, MaxRemovals: cfg.SyncMaxRemovals})
	log.Printf("Refresh data: %s mode, at most %d removals per run", cfg.SyncMode, cfg.SyncMaxRemovals)

	router := handlers.NewRouter(handlers.Deps{
		Members:   luma,
		Sync:      runner,
		PingDB:    func(ctx context.Context) error { return database.Ping(ctx, db) },
		Frontend:  frontend.Dist(),
		Guard:     guard,
		OIDC:      oidc,
		PublicURL: cfg.PublicURL,
		Access:    access.NewStore(db, cfg.SignInDomain),
	})

	srv := &http.Server{
		Addr:              net.JoinHostPort(cfg.Host, cfg.Port),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("orbit listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

// command runs one of the server's commands, from the same image (docs/adr/0009), and returns the exit
// code. They need only DATABASE_URL (and SIGN_IN_DOMAIN for appoint-admin), not the server's config.
func command(cfg *config.Config, name string, args []string) int {
	switch name {
	case "appoint-admin":
		return appointAdmin(cfg, args)
	case "migrate-down-to":
		return migrateDownTo(cfg, args)
	case "print-allowlists":
		return printAllowlists(cfg, args)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q: the commands are appoint-admin, migrate-down-to and print-allowlists\n", name)
		return 2
	}
}

func openDB(cfg *config.Config) (*gorm.DB, error) {
	if cfg.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	return database.Open(context.Background(), cfg.DatabaseURL)
}

// appointAdmin is `orbit appoint-admin [-force] EMAIL`: the first admin of an environment, run once after
// deploying. After that admins hand over on the Access page; -force appoints one anyway, for recovery
// when no admin is left who can, and clears the email's subject binding.
func appointAdmin(cfg *config.Config, args []string) int {
	flags := flag.NewFlagSet("appoint-admin", flag.ContinueOnError)
	force := flags.Bool("force", false, "appoint even though Orbit has an admin (recovery only)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "usage: ./orbit appoint-admin [-force] EMAIL")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	db, err := openDB(cfg)
	if err != nil {
		log.Print(err)
		return 1
	}
	ctx := context.Background()
	if err := database.Migrate(ctx, db); err != nil {
		log.Print(err)
		return 1
	}
	admin, err := access.NewStore(db, cfg.SignInDomain).AppointAdmin(ctx, flags.Arg(0), *force)
	if err != nil {
		log.Print(err)
		return 1
	}
	log.Printf("%s is an admin", admin.Email)
	return 0
}

// migrateDownTo is `orbit migrate-down-to VERSION`, for rolling back to an older release: version 5 is
// what Orbit 1.0.0 can run on (docs/adr/0009).
func migrateDownTo(cfg *config.Config, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: ./orbit migrate-down-to VERSION   (5 to roll back to Orbit 1.0.0)")
		return 2
	}
	version, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, "VERSION must be a number")
		return 2
	}
	db, err := openDB(cfg)
	if err != nil {
		log.Print(err)
		return 1
	}
	if err := database.MigrateDownTo(context.Background(), db, version); err != nil {
		log.Print(err)
		return 1
	}
	log.Printf("database at version %d", version)
	return 0
}

// printAllowlists is `orbit print-allowlists`: 1.0.0's two allowlist variables, worked out from the users
// table, for the rollback runbook (docs/adr/0009). Read-only; it prints staff emails, nothing else.
func printAllowlists(cfg *config.Config, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "usage: ./orbit print-allowlists")
		return 2
	}
	db, err := openDB(cfg)
	if err != nil {
		log.Print(err)
		return 1
	}
	allowed, sync, err := access.NewStore(db, cfg.SignInDomain).LegacyAllowlists(context.Background())
	if err != nil {
		log.Print(err)
		return 1
	}
	fmt.Printf("ORBIT_ALLOWED_EMAILS: %s\nORBIT_SYNC_EMAILS: %s\n", strings.Join(allowed, ","), strings.Join(sync, ","))
	return 0
}
