package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"example.com/starter/internal/biz"
)

type seedWriter struct{ roleWriter }

func (s *Store) WithSeedTransaction(ctx context.Context, fn func(biz.SeedWriter) error) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		return fn(seedWriter{roleWriter{tx{s, ctx}}})
	})
}

// EnsureSystemRole inserts r unless a role has its name, and returns the ID
// of the stored role. A custom role with the name is an error.
func (w seedWriter) EnsureSystemRole(r biz.Role) (string, error) {
	now := time.Now().UTC()
	var stored role
	err := w.collection(rolesCollection).FindOneAndUpdate(w.ctx, bson.D{{Key: "name", Value: r.Name}},
		append(bson.D{{Key: "$setOnInsert", Value: role{ID: r.ID, Name: r.Name, IsSystem: r.IsSystem,
			Permissions: []string{}, CreatedAt: now, UpdatedAt: now}}}, lock...),
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&stored)
	if err != nil {
		return "", err
	}
	if !stored.IsSystem {
		return "", fmt.Errorf("role %q exists as a custom role", r.Name)
	}
	return stored.ID, nil
}

// EnsureAdministrator inserts u as a member of the role with roleID unless
// an account has its email. An existing administrator is marked verified
// and keeps its password.
func (w seedWriter) EnsureAdministrator(u biz.User, roleID string) error {
	users := w.collection(usersCollection)
	result, err := users.UpdateOne(w.ctx, bson.D{{Key: "email", Value: u.Email}},
		bson.D{{Key: "$setOnInsert", Value: newUser(u, []string{roleID})}}, options.UpdateOne().SetUpsert(true))
	if err != nil || result.UpsertedCount == 1 {
		return err
	}
	// A pre-registered address must never receive administrator privileges.
	result, err = users.UpdateOne(w.ctx, bson.D{{Key: "email", Value: u.Email}, {Key: "roleIds", Value: roleID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "emailVerified", Value: true}}}})
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return errors.New("seed email belongs to a non-administrator")
	}
	return nil
}
