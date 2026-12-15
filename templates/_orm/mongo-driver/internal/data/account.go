package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"example.com/starter/internal/biz"
)

// WithAccountTransaction runs fn in a transaction covering the account, its
// single-use tokens and its mail.
func (s *Store) WithAccountTransaction(ctx context.Context, fn func(biz.AccountWriter) error) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		t := tx{s, ctx}
		return fn(accountWriter{outboxWriter{t}, tokenWriter{t}, t})
	})
}

type accountWriter struct {
	outboxWriter
	tokenWriter
	tx
}

// InsertUser stores u as a member of the system role named role. System
// roles cannot be deleted, so reading it needs no claim.
func (w accountWriter) InsertUser(ctx context.Context, u biz.User, role string) error {
	ctx = w.in(ctx)
	var member struct {
		ID string `bson:"_id"`
	}
	err := w.collection(rolesCollection).FindOne(ctx, bson.D{{Key: "name", Value: role}}).Decode(&member)
	missing := errors.Is(err, mongo.ErrNoDocuments)
	if err != nil && !missing {
		return err
	}
	var roleIDs []string
	if !missing {
		roleIDs = []string{member.ID}
	}
	if _, err := w.collection(usersCollection).InsertOne(ctx, newUser(u, roleIDs)); err != nil {
		return userError(err)
	}
	if missing {
		return fmt.Errorf("role %q is missing: run make db-seed", role)
	}
	return nil
}

// lockUser claims the user matching filter for the transaction.
func (w accountWriter) lockUser(ctx context.Context, filter bson.D) (biz.User, bool, error) {
	var row user
	err := w.collection(usersCollection).FindOneAndUpdate(w.in(ctx), filter, lock, returnAfter).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return biz.User{}, false, nil
	}
	if err != nil {
		return biz.User{}, false, err
	}
	return row.entity(), true, nil
}

func (w accountWriter) LockUserByEmail(ctx context.Context, email string) (biz.User, bool, error) {
	return w.lockUser(ctx, bson.D{{Key: "email", Value: email}})
}

func (w accountWriter) LockUser(ctx context.Context, id string) (biz.User, bool, error) {
	return w.lockUser(ctx, bson.D{{Key: "_id", Value: id}})
}

func (w accountWriter) setUser(ctx context.Context, userID string, changes bson.D) error {
	changes = append(changes, bson.E{Key: "updatedAt", Value: time.Now().UTC()})
	_, err := w.collection(usersCollection).UpdateOne(w.in(ctx), bson.D{{Key: "_id", Value: userID}}, bson.D{{Key: "$set", Value: changes}})
	return err
}

func (w accountWriter) SetPasswordDigest(ctx context.Context, userID, digest string) error {
	return w.setUser(ctx, userID, bson.D{{Key: "passwordDigest", Value: digest}})
}

func (w accountWriter) MarkEmailVerified(ctx context.Context, userID string) error {
	return w.setUser(ctx, userID, bson.D{{Key: "emailVerified", Value: true}})
}

func (w accountWriter) RevokeSessions(ctx context.Context, userID, except string) ([]string, error) {
	filter := bson.D{{Key: "userId", Value: userID}}
	if except != "" {
		filter = othersOf(userID, except)
	}
	return revokeSessions(w.in(ctx), w.tx, filter)
}

func (w accountWriter) Profile(ctx context.Context, userID string) (biz.Profile, error) {
	return w.store.Profile(w.in(ctx), userID)
}
