package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// upVerificationTokens stores single-use tokens mailed to prove mailbox
// ownership, keyed by their SHA-256 digest; raw tokens are never stored.
// Issuing a token replaces the user's others of the same purpose.
func upVerificationTokens(ctx context.Context, db *mongo.Database) error {
	return createCollection(ctx, db, "verification_tokens", mongo.IndexModel{
		Keys:    bson.D{{Key: "userId", Value: 1}, {Key: "purpose", Value: 1}},
		Options: options.Index().SetName("verification_tokens_user_purpose_idx"),
	})
}
