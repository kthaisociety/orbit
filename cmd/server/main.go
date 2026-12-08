package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/kthaisociety/growth-portal/frontend"
	"github.com/kthaisociety/growth-portal/internal/auth"
	"github.com/kthaisociety/growth-portal/internal/config"
	"github.com/kthaisociety/growth-portal/internal/database"
	"github.com/kthaisociety/growth-portal/internal/handlers"
	"github.com/kthaisociety/growth-portal/internal/lumaservice"
	"github.com/kthaisociety/growth-portal/internal/tagging"
	"github.com/kthaisociety/growth-portal/internal/tagsync"
)

func main() {
	// Best effort: in a container the variables are set directly and there's no .env.
	_ = godotenv.Load()

	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatal(err)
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
		guard = auth.NewGuard(sessions, cfg.Policy())
		oidc = auth.NewOIDC(oidcCfg)
		log.Printf("sign-in with %s (%s, %s); %d allowed, %d may sync", cfg.OIDCProvider, cfg.OIDCIssuer, cfg.AppEnv, len(cfg.AllowedEmails), len(cfg.SyncEmails))
	} else {
		dev := cfg.DevUser()
		guard = auth.NewDevGuard(dev, cfg.Policy())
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
	})

	srv := &http.Server{
		Addr:              net.JoinHostPort(cfg.Host, cfg.Port),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("growth-portal listening on %s", srv.Addr)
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
