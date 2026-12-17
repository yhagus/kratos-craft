package data

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
)

// Collections, named after the relational tables they replace.
const (
	rolesCollection              = "roles"
	usersCollection              = "users"
	sessionsCollection           = "sessions"
	spentRefreshTokensCollection = "spent_refresh_tokens"
	verificationTokensCollection = "verification_tokens"
	outboxEventsCollection       = "outbox_events"
	auditEventsCollection        = "audit_events"
)

// Store keeps business data in MongoDB. Changes spanning several documents
// run in transactions, which need a replica set.
type Store struct{ db *Database }

// NewStore returns a store on db.
func NewStore(db *Database) (*Store, error) {
	return &Store{db: db}, nil
}

func (s *Store) collection(name string) *mongo.Collection {
	return s.db.db.Collection(name)
}

// transactionOptions read one snapshot and commit to a majority, so a
// transaction sees no write it could later lose.
var transactionOptions = options.Transaction().SetReadConcern(readconcern.Snapshot())

// transaction runs fn in a transaction, passing it a context bound to the
// transaction. A transaction that writes a document another uncommitted one
// wrote aborts with a write conflict and runs fn again, so fn must reset
// whatever it reports, and must return every database error unwrapped or
// wrapped with %w for the retry to see it.
func (s *Store) transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	session, err := s.db.client.StartSession()
	if err != nil {
		return err
	}
	defer session.EndSession(context.WithoutCancel(ctx))
	_, err = session.WithTransaction(ctx, func(txCtx context.Context) (any, error) {
		// WithTransaction retries transient errors for up to two minutes
		// without watching ctx, so an unreachable server would hold up
		// shutdown. A cancelled ctx's error is not transient: it stops the
		// retries.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, fn(txCtx)
	}, transactionOptions)
	return err
}

// lock is an update that claims a document until the transaction ends, like
// a row lock: a concurrent transaction that writes it conflicts and retries
// after this one ends. Concurrent claims serialize the same way.
var lock = bson.D{{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}}}

// returnAfter makes FindOneAndUpdate return the updated document.
var returnAfter = options.FindOneAndUpdate().SetReturnDocument(options.After)

// tx is the part of a transactional writer that reaches the transaction.
type tx struct {
	store *Store
	// ctx carries the transaction's session.
	ctx context.Context
}

// in binds ctx, as passed by the business layer, to the transaction.
func (t tx) in(ctx context.Context) context.Context {
	return mongo.NewSessionContext(ctx, mongo.SessionFromContext(t.ctx))
}

func (t tx) collection(name string) *mongo.Collection {
	return t.store.collection(name)
}
