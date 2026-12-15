// Command outbox commits one password-changed mail to a generated project's
// outbox, the way a business operation does, so a smoke test can watch a
// worker deliver it. The test copies it into a project with module
// example.org/smoke and passes the recipient as the only argument. Replace
// it with a public mail-producing operation once one exists.
package main

import (
	"context"
	"encoding/hex"
	"log"
	"os"
	"time"

	"example.org/smoke/internal/biz"
	"example.org/smoke/internal/conf"
	"example.org/smoke/internal/data"
)

func main() {
	cfg, err := conf.Load()
	if err != nil {
		log.Fatal(err)
	}
	key, err := hex.DecodeString(cfg.OutboxEncryptionKey)
	if err != nil {
		log.Fatal(err)
	}
	outbox, err := biz.NewOutbox(key)
	if err != nil {
		log.Fatal(err)
	}
	pool, err := data.Open(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	store, err := data.NewStore(pool)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	mail := biz.NewMail(biz.MailPasswordChanged, biz.MailPayload{To: os.Args[1], Name: "Smoke"}, time.Time{})
	err = store.WithOutboxTransaction(ctx, func(w biz.OutboxWriter) error {
		_, err := outbox.Record(ctx, w, mail)
		return err
	})
	if err != nil {
		log.Fatal(err)
	}
}
