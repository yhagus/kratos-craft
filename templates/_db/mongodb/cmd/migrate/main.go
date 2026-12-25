package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
	"example.com/starter/migrations"
)

const usage = `usage: migrate up|down|status
       migrate create NAME`

func main() {
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 2 && args[0] == "create":
		err = create(args[1])
	case len(args) == 1 && (args[0] == "up" || args[0] == "down" || args[0] == "status"):
		err = run(context.Background(), args[0])
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run executes command against the configured database. It reports an
// unfinished migration as is and hides other database errors, which can
// name the server and its account.
func run(ctx context.Context, command string) error {
	cfg, err := conf.Load()
	if err != nil {
		return err
	}
	err = migrate(ctx, cfg, command)
	if _, ok := errors.AsType[*migrations.UnfinishedError](err); ok {
		return err
	}
	if err != nil {
		return errors.New("migration failed: check MongoDB connectivity, credentials and migration history")
	}
	return nil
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
	}
	return nil
}
