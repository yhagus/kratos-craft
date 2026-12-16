package data

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"example.com/starter/internal/biz"
)

// verificationToken is a single-use token, keyed by its SHA-256 digest.
type verificationToken struct {
	Digest    []byte           `bson:"_id"`
	UserID    string           `bson:"userId"`
	Purpose   biz.TokenPurpose `bson:"purpose"`
	ExpiresAt time.Time        `bson:"expiresAt"`
	CreatedAt time.Time        `bson:"createdAt"`
}

// tokenWriter implements biz.TokenWriter inside a transaction. Producers
// embed it in their own transactional writer, next to outboxWriter.
type tokenWriter struct{ tx }

func (w tokenWriter) ReplaceTokens(ctx context.Context, t biz.OneTimeToken) error {
	ctx = w.in(ctx)
	tokens := w.collection(verificationTokensCollection)
	if _, err := tokens.DeleteMany(ctx, bson.D{{Key: "userId", Value: t.UserID}, {Key: "purpose", Value: t.Purpose}}); err != nil {
		return err
	}
	_, err := tokens.InsertOne(ctx, verificationToken{Digest: t.Digest, UserID: t.UserID, Purpose: t.Purpose,
		ExpiresAt: t.ExpiresAt, CreatedAt: time.Now().UTC()})
	return err
}

func (w tokenWriter) FindToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	var r verificationToken
	err := w.collection(verificationTokensCollection).FindOne(w.in(ctx),
		bson.D{{Key: "_id", Value: digest}, {Key: "purpose", Value: purpose}}).Decode(&r)
	return tokenResult(r, err)
}

// TakeToken deletes and returns the token. Of concurrent redeemers, the
// first deletion wins; the others conflict, retry and find it gone.
func (w tokenWriter) TakeToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	var r verificationToken
	err := w.collection(verificationTokensCollection).FindOneAndDelete(w.in(ctx),
		bson.D{{Key: "_id", Value: digest}, {Key: "purpose", Value: purpose}}).Decode(&r)
	return tokenResult(r, err)
}

// tokenResult maps a decoded token document and the error of its lookup to
// the biz token, reporting a missing document as not found.
func tokenResult(r verificationToken, err error) (biz.OneTimeToken, bool, error) {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return biz.OneTimeToken{}, false, nil
	}
	if err != nil {
		return biz.OneTimeToken{}, false, err
	}
	return biz.OneTimeToken{Digest: r.Digest, UserID: r.UserID, Purpose: r.Purpose, ExpiresAt: r.ExpiresAt}, true, nil
}

func (s *Store) TokenActive(ctx context.Context, purpose biz.TokenPurpose, digest []byte, now time.Time) (bool, error) {
	count, err := s.collection(verificationTokensCollection).CountDocuments(ctx, bson.D{
		{Key: "_id", Value: digest}, {Key: "purpose", Value: purpose}, {Key: "expiresAt", Value: bson.D{{Key: "$gt", Value: now}}},
	})
	return count == 1, err
}
