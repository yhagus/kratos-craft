package main

import (
	"context"
	"errors"
	"log"
	"time"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := conf.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateSeed(); err != nil {
		return err
	}
	pool, err := data.Open(cfg)
	if err != nil {
		return errors.New("check database configuration")
	}
	defer pool.Close()
	store, err := data.NewStore(pool)
	if err != nil {
		return errors.New("cannot open database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := biz.Seed(ctx, store, cfg.SeedAdminEmail, cfg.SeedAdminPassword); err != nil {
		return errors.New("seed failed: check migrations, database connectivity and administrator credentials")
	}
	return nil
}
