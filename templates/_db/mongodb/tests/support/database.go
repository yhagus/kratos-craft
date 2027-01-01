// Package support starts the database the feature tests run against and
// reaches the stored state they cannot observe through public interfaces.
// Every database layer supplies this package with the same API, so the
// shared suite runs unchanged on each of them.
package support

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

const (
	password = "test-mongodb-secret"
	// startAttempts limits the containers tried for one database.
	startAttempts = 3
)

// Database is an empty database server that lives as long as one test.
type Database struct {
	// Container runs the server. Pause it to simulate an outage.
	Container tc.Container
	// Env holds the settings that point the application at the server.
	Env map[string]string
}

// StartDatabase starts a single-node replica set, which transactions need,
// and removes it when t ends.
func StartDatabase(t *testing.T) Database {
	t.Helper()
	ctx := t.Context()
	var db *mongodb.MongoDBContainer
	for attempt := 1; ; attempt++ {
		var err error
		db, err = mongodb.Run(ctx, "mongo:8.0",
			mongodb.WithUsername("starter"),
			mongodb.WithPassword(password),
			mongodb.WithReplicaSet("rs0"),
		)
		tc.CleanupContainer(t, db)
		if err == nil {
			break
		}
		if attempt == startAttempts || !portTaken(ctx, db) {
			t.Fatal(err)
		}
		t.Logf("MongoDB found its port taken, starting another container: %v", err)
	}
	addr, err := db.PortEndpoint(ctx, "27017/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	return Database{Container: db, Env: map[string]string{
		"DB_ADDR": addr, "DB_PASSWORD": password, "DB_NAME": "starter", "DB_USER": "starter", "DB_SSLMODE": "disable",
	}}
}

// portTaken reports whether MongoDB exited because it could not listen. The
// image starts it once to create the user and then again to serve, and the
// second start occasionally finds the port of the first still in use.
func portTaken(ctx context.Context, db *mongodb.MongoDBContainer) bool {
	const cannotListen = 48 // exit code of mongod
	if db == nil {
		return false
	}
	state, err := db.State(ctx)
	return err == nil && !state.Running && state.ExitCode == cannotListen
}

// LatestMigration returns the newest migration as `make db-status` names
// it. Call it from the project root.
func LatestMigration(t *testing.T) string {
	t.Helper()
	migrations, err := filepath.Glob("migrations/[0-9]*.go")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	return strings.TrimSuffix(filepath.Base(migrations[len(migrations)-1]), ".go")
}

func open(t *testing.T, cfg *conf.Config) *data.Database {
	t.Helper()
	db, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// State reads and adjusts stored records directly, for checks and fixtures
// that public interfaces do not offer.
type State struct{ db *mongo.Database }

// OpenState connects to the configured database until t ends.
func OpenState(t *testing.T, cfg *conf.Config) *State {
	t.Helper()
	return &State{db: open(t, cfg).Mongo()}
}

func (s *State) insert(t *testing.T, collection string, doc bson.D) {
	t.Helper()
	if _, err := s.db.Collection(collection).InsertOne(t.Context(), doc); err != nil {
		t.Fatal(err)
	}
}

func (s *State) update(t *testing.T, collection string, filter, set bson.D) {
	t.Helper()
	if _, err := s.db.Collection(collection).UpdateMany(t.Context(), filter, bson.D{{Key: "$set", Value: set}}); err != nil {
		t.Fatal(err)
	}
}

// find decodes the document matching filter into out and reports whether
// there was one.
func (s *State) find(t *testing.T, collection string, filter bson.D, out any) bool {
	t.Helper()
	err := s.db.Collection(collection).FindOne(t.Context(), filter).Decode(out)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

// Now returns the clock the application stores times with, at the
// database's millisecond precision.
func (s *State) Now(t *testing.T) time.Time {
	t.Helper()
	return time.Now().UTC().Truncate(time.Millisecond)
}

// User is a stored account.
type User struct {
	ID, Email, Name, PasswordDigest string
	EmailVerified                   bool
	// RoleIDs lists the assigned roles in ID order.
	RoleIDs []string
}

// InsertUser stores u without roles.
func (s *State) InsertUser(t *testing.T, u User) {
	t.Helper()
	now := time.Now().UTC()
	s.insert(t, "users", bson.D{{Key: "_id", Value: u.ID}, {Key: "email", Value: u.Email}, {Key: "name", Value: u.Name},
		{Key: "passwordDigest", Value: u.PasswordDigest}, {Key: "emailVerified", Value: u.EmailVerified},
		{Key: "roleIds", Value: bson.A{}}, {Key: "createdAt", Value: now}, {Key: "updatedAt", Value: now}})
}

// User returns the account stored under email.
func (s *State) User(t *testing.T, email string) (User, bool) {
	t.Helper()
	var doc struct {
		ID             string   `bson:"_id"`
		Email          string   `bson:"email"`
		Name           string   `bson:"name"`
		PasswordDigest string   `bson:"passwordDigest"`
		EmailVerified  bool     `bson:"emailVerified"`
		RoleIDs        []string `bson:"roleIds"`
	}
	if !s.find(t, "users", bson.D{{Key: "email", Value: email}}, &doc) {
		return User{}, false
	}
	u := User{ID: doc.ID, Email: doc.Email, Name: doc.Name, PasswordDigest: doc.PasswordDigest, EmailVerified: doc.EmailVerified}
	if len(doc.RoleIDs) > 0 {
		u.RoleIDs = slices.Sorted(slices.Values(doc.RoleIDs))
	}
	return u, true
}

// SetEmailVerified marks the account stored under email.
func (s *State) SetEmailVerified(t *testing.T, email string, verified bool) {
	t.Helper()
	s.update(t, "users", bson.D{{Key: "email", Value: email}}, bson.D{{Key: "emailVerified", Value: verified}})
}

// Role is a stored role.
type Role struct {
	ID       string
	IsSystem bool
	// Permissions lists the grants in name order.
	Permissions []string
}

// InsertRole stores a custom role without grants.
func (s *State) InsertRole(t *testing.T, id, name string) {
	t.Helper()
	now := time.Now().UTC()
	s.insert(t, "roles", bson.D{{Key: "_id", Value: id}, {Key: "name", Value: name}, {Key: "description", Value: ""},
		{Key: "isSystem", Value: false}, {Key: "permissions", Value: bson.A{}}, {Key: "createdAt", Value: now}, {Key: "updatedAt", Value: now}})
}

// DeleteRole removes the role named name.
func (s *State) DeleteRole(t *testing.T, name string) {
	t.Helper()
	if _, err := s.db.Collection("roles").DeleteOne(t.Context(), bson.D{{Key: "name", Value: name}}); err != nil {
		t.Fatal(err)
	}
}

// Role returns the role named name.
func (s *State) Role(t *testing.T, name string) (Role, bool) {
	t.Helper()
	var doc struct {
		ID          string   `bson:"_id"`
		IsSystem    bool     `bson:"isSystem"`
		Permissions []string `bson:"permissions"`
	}
	if !s.find(t, "roles", bson.D{{Key: "name", Value: name}}, &doc) {
		return Role{}, false
	}
	r := Role{ID: doc.ID, IsSystem: doc.IsSystem}
	if len(doc.Permissions) > 0 {
		r.Permissions = slices.Sorted(slices.Values(doc.Permissions))
	}
	return r, true
}

// ReplaceGrants sets the permissions of the role named name.
func (s *State) ReplaceGrants(t *testing.T, name string, permissions ...string) {
	t.Helper()
	if permissions == nil {
		permissions = []string{}
	}
	s.update(t, "roles", bson.D{{Key: "name", Value: name}}, bson.D{{Key: "permissions", Value: permissions}})
}

// RefuseGrant makes the database reject new grants of permission, so a role
// change fails after its first writes. allow lifts the refusal.
func (s *State) RefuseGrant(t *testing.T, permission string) (allow func()) {
	t.Helper()
	return s.validate(t, "roles", bson.D{{Key: "permissions", Value: bson.D{{Key: "$ne", Value: permission}}}})
}

// BreakProfiles makes the application fail every read of an account's
// profile, the last step of a registration, so it fails after it recorded
// its mail. Call repair to end the fault.
func (s *State) BreakProfiles(t *testing.T) (repair func()) {
	t.Helper()
	// The application cannot decode grants wrapped in another list.
	setGrants := func(value any) {
		t.Helper()
		_, err := s.db.Collection("roles").UpdateMany(t.Context(), bson.D{},
			mongo.Pipeline{{{Key: "$set", Value: bson.D{{Key: "permissions", Value: value}}}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	setGrants(bson.A{"$permissions"})
	return func() {
		t.Helper()
		setGrants(bson.D{{Key: "$first", Value: "$permissions"}})
	}
}

// RefuseMail makes the database reject new outbox events, so a change that
// records mail fails. Call allow to end the refusal.
func (s *State) RefuseMail(t *testing.T) (allow func()) {
	t.Helper()
	// Events already stored are older and stay valid.
	return s.validate(t, "outbox_events", bson.D{{Key: "createdAt", Value: bson.D{{Key: "$lt", Value: time.Now().UTC()}}}})
}

// validate makes the database reject writes to collection that do not match
// validator, until lift is called.
func (s *State) validate(t *testing.T, collection string, validator bson.D) (lift func()) {
	t.Helper()
	set := func(validator bson.D) {
		t.Helper()
		// Moderate validation leaves stored documents that already break the
		// rule alone.
		err := s.db.RunCommand(t.Context(), bson.D{{Key: "collMod", Value: collection},
			{Key: "validator", Value: validator}, {Key: "validationLevel", Value: "moderate"}}).Err()
		if err != nil {
			t.Fatal(err)
		}
	}
	set(validator)
	return func() {
		t.Helper()
		set(bson.D{})
	}
}

// BackdateSession moves the session's creation age into the past.
func (s *State) BackdateSession(t *testing.T, id string, age time.Duration) {
	t.Helper()
	s.update(t, "sessions", bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "createdAt", Value: time.Now().UTC().Add(-age)}})
}

// ExpireSession ends the session's lifetime.
func (s *State) ExpireSession(t *testing.T, id string) {
	t.Helper()
	s.update(t, "sessions", bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "expiresAt", Value: time.Now().UTC().Add(-time.Second)}})
}

// ExpireTokens ends the lifetime of every single-use token with purpose.
func (s *State) ExpireTokens(t *testing.T, purpose biz.TokenPurpose) {
	t.Helper()
	s.update(t, "verification_tokens", bson.D{{Key: "purpose", Value: string(purpose)}},
		bson.D{{Key: "expiresAt", Value: time.Now().UTC().Add(-time.Second)}})
}

// TokenExpiry returns when the pending single-use token with purpose for the
// account under email expires.
func (s *State) TokenExpiry(t *testing.T, email string, purpose biz.TokenPurpose) time.Time {
	t.Helper()
	u, ok := s.User(t, email)
	if !ok {
		t.Fatalf("no account under %s", email)
	}
	var token struct {
		ExpiresAt time.Time `bson:"expiresAt"`
	}
	if !s.find(t, "verification_tokens", bson.D{{Key: "userId", Value: u.ID}, {Key: "purpose", Value: string(purpose)}}, &token) {
		t.Fatalf("no %s token for %s", purpose, email)
	}
	return token.ExpiresAt
}

// OutboxEvent is the stored delivery state of one mail.
type OutboxEvent struct {
	State     string
	Attempts  int
	LastError string
	// Payload is the encrypted content, nil once erased.
	Payload                []byte
	AvailableAt, UpdatedAt time.Time
}

// OutboxEvent returns the event stored under id.
func (s *State) OutboxEvent(t *testing.T, id string) (OutboxEvent, bool) {
	t.Helper()
	var doc struct {
		State       string    `bson:"state"`
		Attempts    int       `bson:"attempts"`
		LastError   *string   `bson:"lastError"`
		Payload     []byte    `bson:"payload"`
		AvailableAt time.Time `bson:"availableAt"`
		UpdatedAt   time.Time `bson:"updatedAt"`
	}
	if !s.find(t, "outbox_events", bson.D{{Key: "_id", Value: id}}, &doc) {
		return OutboxEvent{}, false
	}
	e := OutboxEvent{State: doc.State, Attempts: doc.Attempts, Payload: doc.Payload, AvailableAt: doc.AvailableAt, UpdatedAt: doc.UpdatedAt}
	if doc.LastError != nil {
		e.LastError = *doc.LastError
	}
	return e, true
}

// OutboxCount includes delivered events, whose payloads the worker erases.
func (s *State) OutboxCount(t *testing.T) int64 {
	t.Helper()
	n, err := s.db.Collection("outbox_events").CountDocuments(t.Context(), bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// LatestOutboxEvent returns the ID of the outbox event recorded last. IDs
// are UUIDv7, so they sort in recording order.
func (s *State) LatestOutboxEvent(t *testing.T) string {
	t.Helper()
	var doc struct {
		ID string `bson:"_id"`
	}
	err := s.db.Collection("outbox_events").FindOne(t.Context(), bson.D{},
		options.FindOne().SetSort(bson.D{{Key: "_id", Value: -1}})).Decode(&doc)
	if err != nil {
		t.Fatal(err)
	}
	return doc.ID
}

// MakeOutboxDue makes a pending retry due now instead of after its backoff.
func (s *State) MakeOutboxDue(t *testing.T, id string) {
	t.Helper()
	s.update(t, "outbox_events", bson.D{{Key: "_id", Value: id}, {Key: "state", Value: "pending"}},
		bson.D{{Key: "availableAt", Value: time.Now().UTC()}})
}

// LoseHandoff backdates the queued event's handoff by an hour, as if the
// queue had lost its task. The task itself stays, so the next handoff
// duplicates it.
func (s *State) LoseHandoff(t *testing.T, id string) {
	t.Helper()
	s.update(t, "outbox_events", bson.D{{Key: "_id", Value: id}, {Key: "state", Value: "queued"}},
		bson.D{{Key: "queuedAt", Value: time.Now().UTC().Add(-time.Hour)}})
}

// ExpireClaim ends the claim a worker holds on the event, as if the worker
// had stopped long ago.
func (s *State) ExpireClaim(t *testing.T, id string) {
	t.Helper()
	s.update(t, "outbox_events", bson.D{{Key: "_id", Value: id}, {Key: "state", Value: "processing"}},
		bson.D{{Key: "claimedUntil", Value: time.Now().UTC().Add(-time.Second)}})
}

// AuditEvent is a stored audit record with empty strings for absent fields.
type AuditEvent struct {
	Action, Outcome, Reason, Actor, Session, TargetType, Target, IP, RequestID, TraceID string
	// Details is the JSON object of safe values.
	Details string
}

// AuditEvents returns the audit records that occurred since since, oldest first.
func (s *State) AuditEvents(t *testing.T, since time.Time) []AuditEvent {
	t.Helper()
	cursor, err := s.db.Collection("audit_events").Find(t.Context(),
		bson.D{{Key: "occurredAt", Value: bson.D{{Key: "$gte", Value: since}}}},
		options.Find().SetSort(bson.D{{Key: "occurredAt", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	var docs []struct {
		Action     string `bson:"action"`
		Outcome    string `bson:"outcome"`
		Reason     string `bson:"reason"`
		ActorID    string `bson:"actorId"`
		SessionID  string `bson:"sessionId"`
		TargetType string `bson:"targetType"`
		TargetID   string `bson:"targetId"`
		IP         string `bson:"ip"`
		RequestID  string `bson:"requestId"`
		TraceID    string `bson:"traceId"`
		Details    bson.M `bson:"details"`
	}
	if err := cursor.All(t.Context(), &docs); err != nil {
		t.Fatal(err)
	}
	out := make([]AuditEvent, len(docs))
	for i, d := range docs {
		details, err := json.Marshal(d.Details)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = AuditEvent{Action: d.Action, Outcome: d.Outcome, Reason: d.Reason, Actor: d.ActorID, Session: d.SessionID,
			TargetType: d.TargetType, Target: d.TargetID, IP: d.IP, RequestID: d.RequestID, TraceID: d.TraceID, Details: string(details)}
	}
	return out
}
