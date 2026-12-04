package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/manujkathuria/neo-soft/internal/audit"
	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/health"
	"github.com/manujkathuria/neo-soft/internal/httpapi"
	"github.com/manujkathuria/neo-soft/internal/memberships"
	"github.com/manujkathuria/neo-soft/internal/rbac"
	"github.com/manujkathuria/neo-soft/internal/tenants"
)

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dsn := os.Getenv("APP_DATABASE_URL")
	if dsn == "" {
		return errors.New("APP_DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return errors.New("invalid APP_DATABASE_URL")
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxIdleTime(5 * time.Minute)

	tokens, err := auth.NewTokens(os.Getenv("AUTH_JWT_KEY"))
	if err != nil {
		return err
	}
	authRepo := auth.NewRepository(db)
	authService, err := auth.NewService(authRepo, tokens)
	if err != nil {
		return fmt.Errorf("initialize authentication: %w", err)
	}

	sessions := auth.NewSessionHandler(auth.NewSessionService(authRepo, tokens))

	addr := os.Getenv("API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}

	rbacRepo := rbac.NewRepository(db)
	access := rbac.NewService(rbacRepo)
	members := memberships.NewHandler(memberships.NewService(memberships.NewRepository(db), access))
	roles := rbac.NewRoleHandler(rbac.NewRoleService(rbacRepo, access))
	router := httpapi.NewRouter(health.NewHandler(db), auth.NewHandler(authService), sessions, members, roles, tenants.NewHandler(tenants.NewService(tenants.NewRepository(db))), auth.NewProfileHandler(auth.NewProfileService(authRepo)), audit.NewHandler(audit.NewService(audit.NewRepository(db), access)))
	if dir := os.Getenv("API_DOCS_DIR"); dir != "" {
		httpapi.RegisterDocs(router, dir)
	}

	server := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("API listening on %s", listener.Addr())
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	select {
	case err = <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve API: %w", err)
	case <-ctx.Done():
		// Restore default signal handling so a second signal can stop the process.
		stop()
	}

	// Keep shutdown independent of the canceled signal context so requests can drain.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	log.Print("API shutting down")
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down API: %w", errors.Join(err, server.Close()))
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve API: %w", err)
	}
	return nil
}
