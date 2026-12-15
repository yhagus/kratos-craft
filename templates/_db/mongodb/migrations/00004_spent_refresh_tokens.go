package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// upSpentRefreshTokens stores the digests of rotated refresh tokens, keyed by
// digest, so reusing one revokes its session.
func upSpentRefreshTokens(ctx context.Context, db *mongo.Database) error {
	return createCollection(ctx, db, "spent_refresh_tokens", mongo.IndexModel{
		Keys:    bson.D{{Key: "sessionId", Value: 1}},
		Options: options.Index().SetName("spent_refresh_session_idx"),
	})
}
