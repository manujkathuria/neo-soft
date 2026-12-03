package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/manujkathuria/neo-soft/internal/seed"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL is required; use the migrator account")
	}
	if len(os.Args) != 1 {
		return fmt.Errorf("usage: go run ./cmd/seed (configuration comes from environment)")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("invalid database connection configuration")
	}
	defer db.Close()
	db.SetMaxOpenConns(2)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("cannot connect to seed database")
	}
	created, err := seed.Run(ctx, db, seed.Config{
		PlatformAdminPassword: os.Getenv("SEED_PLATFORM_ADMIN_PASSWORD"),
		PriyaPassword:         os.Getenv("SEED_PRIYA_PASSWORD"),
		RohanPassword:         os.Getenv("SEED_ROHAN_PASSWORD"),
	})
	if err != nil {
		return err
	}
	if created {
		fmt.Println("Showcase seed v1 completed.")
	} else {
		fmt.Println("Showcase seed v1 already completed; existing data unchanged.")
	}
	return nil
}
