package main

import (
	"context"
	"fmt"
	"os"

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
	"example.com/starter/migrations"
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
		fmt.Fprintln(os.Stderr, "Migration failed. Check MongoDB connectivity, credentials and migration history.")
		os.Exit(1)
	}
}

func migrate(ctx context.Context, cfg *conf.Config, command string) error {
	db, err := data.Open(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	switch command {
	case "up":
		return migrations.Up(ctx, db.Mongo())
	case "down":
		return migrations.Down(ctx, db.Mongo())
	case "status":
		history, err := migrations.History(ctx, db.Mongo())
		if err != nil {
			return err
		}
		for _, entry := range history {
			state := "pending"
			if entry.Applied {
				state = "applied"
			}
			fmt.Println(state, entry.Name)
		}
		return nil
	default:
		return fmt.Errorf("invalid command")
	}
}
