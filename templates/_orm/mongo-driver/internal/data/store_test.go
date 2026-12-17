package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// A transaction against an unreachable server ends soon after its context
// is cancelled, so the worker can stop while the database is down.
func TestTransactionStopsRetryingOnceCancelled(t *testing.T) {
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:1/?directConnection=true&serverSelectionTimeoutMS=200"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	store := &Store{db: &Database{client: client, db: client.Database("unreachable")}}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(500*time.Millisecond, cancel)
	begin := time.Now()
	err = store.transaction(ctx, func(ctx context.Context) error {
		return store.collection(outboxEventsCollection).FindOne(ctx, bson.D{}).Err()
	})
	if elapsed := time.Since(begin); elapsed > 5*time.Second {
		t.Fatalf("transaction returned %v after %s, want soon after cancellation", err, elapsed)
	}
	if err == nil || errors.Is(err, mongo.ErrNoDocuments) {
		t.Fatalf("transaction error = %v, want the server or cancellation error", err)
	}
}
