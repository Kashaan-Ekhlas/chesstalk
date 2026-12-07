// Command migrate applies or rolls back the embedded database migrations.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		dsn  string
		down bool
	)
	flag.StringVar(&dsn, "database-url", os.Getenv("DATABASE_URL"), "Postgres connection string (defaults to DATABASE_URL)")
	flag.BoolVar(&down, "down", false, "roll back the most recent migration instead of applying pending ones")
	flag.Parse()

	if dsn == "" {
		return fmt.Errorf("DATABASE_URL or -database-url is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if down {
		if err := store.MigrateDown(ctx, dsn); err != nil {
			return err
		}
		fmt.Println("rolled back one migration")
		return nil
	}
	if err := store.Migrate(ctx, dsn); err != nil {
		return err
	}
	fmt.Println("migrations applied")
	return nil
}
