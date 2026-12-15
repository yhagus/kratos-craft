package data

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"

	"example.com/starter/internal/biz"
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
	_, err = session.WithTransaction(ctx, func(ctx context.Context) (any, error) {
		return nil, fn(ctx)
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

func (s *Store) WithRoleTransaction(ctx context.Context, fn func(biz.RoleWriter) error) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		return fn(roleWriter{tx{s, ctx}})
	})
}

type roleWriter struct{ tx }

type role struct {
	ID          string    `bson:"_id"`
	Name        string    `bson:"name"`
	Description string    `bson:"description"`
	IsSystem    bool      `bson:"isSystem"`
	Permissions []string  `bson:"permissions"`
	CreatedAt   time.Time `bson:"createdAt"`
	UpdatedAt   time.Time `bson:"updatedAt"`
}

func (row role) entity() biz.Role {
	r := biz.Role{ID: row.ID, Name: row.Name, Description: row.Description, IsSystem: row.IsSystem,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
	if len(row.Permissions) > 0 {
		r.Permissions = slices.Clone(row.Permissions)
	}
	return r
}

func (w roleWriter) InsertRole(ctx context.Context, r biz.Role) error {
	now := time.Now().UTC()
	_, err := w.collection(rolesCollection).InsertOne(w.in(ctx), role{ID: r.ID, Name: r.Name, Description: r.Description,
		IsSystem: r.IsSystem, Permissions: []string{}, CreatedAt: now, UpdatedAt: now})
	return roleWriteError(err)
}

// errDuplicateGrant reports a permission granted twice, which a relational
// primary key would refuse.
var errDuplicateGrant = errors.New("permission granted twice")

// Grant adds permissions to the role, keeping them in name order.
func (w roleWriter) Grant(ctx context.Context, id string, permissions []string) error {
	if len(permissions) == 0 {
		return nil
	}
	if hasDuplicates(permissions) {
		return errDuplicateGrant
	}
	result, err := w.collection(rolesCollection).UpdateOne(w.in(ctx),
		bson.D{{Key: "_id", Value: id}, {Key: "permissions", Value: bson.D{{Key: "$nin", Value: permissions}}}},
		bson.D{{Key: "$push", Value: bson.D{{Key: "permissions", Value: bson.D{
			{Key: "$each", Value: permissions}, {Key: "$sort", Value: 1},
		}}}}})
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return errDuplicateGrant
	}
	return nil
}

func hasDuplicates(values []string) bool {
	sorted := slices.Sorted(slices.Values(values))
	return len(slices.Compact(sorted)) != len(values)
}

func (w roleWriter) ReplaceGrants(id string, permissions []string) error {
	if hasDuplicates(permissions) {
		return errDuplicateGrant
	}
	_, err := w.collection(rolesCollection).UpdateOne(w.ctx, bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "permissions", Value: slices.Sorted(slices.Values(permissions))}}}})
	return err
}

func (s *Store) Roles(ctx context.Context, id string) ([]biz.Role, error) {
	filter := bson.D{}
	if id != "" {
		filter = bson.D{{Key: "_id", Value: id}}
	}
	cursor, err := s.collection(rolesCollection).Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var rows []role
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	if id != "" && len(rows) == 0 {
		return nil, biz.Failure("NOT_FOUND")
	}
	var roles []biz.Role
	for _, row := range rows {
		roles = append(roles, row.entity())
	}
	return roles, nil
}

func roleWriteError(err error) error {
	if mongo.IsDuplicateKeyError(err) {
		return biz.Failure("ROLE_NAME_TAKEN")
	}
	return err
}

func (w roleWriter) LockedRole(id string) (biz.Role, error) {
	var row role
	err := w.collection(rolesCollection).FindOneAndUpdate(w.ctx, bson.D{{Key: "_id", Value: id}}, lock, returnAfter).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return biz.Role{}, biz.Failure("NOT_FOUND")
	}
	if err != nil {
		return biz.Role{}, err
	}
	return row.entity(), nil
}

func (w roleWriter) UpdateRole(r biz.Role) error {
	_, err := w.collection(rolesCollection).UpdateOne(w.ctx, bson.D{{Key: "_id", Value: r.ID}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "name", Value: r.Name}, {Key: "description", Value: r.Description}, {Key: "updatedAt", Value: time.Now().UTC()},
		}}})
	return roleWriteError(err)
}

// DeleteRole removes the role and its memberships.
func (w roleWriter) DeleteRole(id string) error {
	if _, err := w.collection(rolesCollection).DeleteOne(w.ctx, bson.D{{Key: "_id", Value: id}}); err != nil {
		return err
	}
	_, err := w.collection(usersCollection).UpdateMany(w.ctx, bson.D{{Key: "roleIds", Value: id}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "roleIds", Value: id}}}})
	return err
}
