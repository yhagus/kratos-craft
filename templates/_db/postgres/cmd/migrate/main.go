package main

import (
	"context"
	"fmt"
	"os"

	"github.com/pressly/goose/v3"

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: migrate up|down|status")
		os.Exit(2)
	}
	cfg, err := conf.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := migrate(context.Background(), cfg, os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "Migration failed. Check PostgreSQL connectivity, credentials and migration files.")
		os.Exit(1)
	}
}

func migrate(ctx context.Context, cfg *conf.Config, command string) error {
	db, err := data.Open(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"))
	if err != nil {
		return err
	}
	switch command {
	case "up":
		_, err = provider.Up(ctx)
	case "down":
		_, err = provider.Down(ctx)
	case "status":
		history, err := provider.Status(ctx)
		if err != nil {
			return err
		}
		for _, entry := range history {
			fmt.Println(entry.State, entry.Source.Path)
		}
	default:
		return fmt.Errorf("invalid command")
	}
	return err
}
