package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// upSessions stores sign-ins. A live session holds the digest of its current
// refresh token, unique among sessions; a revoked one holds none.
func upSessions(ctx context.Context, db *mongo.Database) error {
	return createCollection(ctx, db, "sessions",
		mongo.IndexModel{
			Keys:    bson.D{{Key: "userId", Value: 1}, {Key: "createdAt", Value: -1}},
			Options: options.Index().SetName("sessions_user_idx"),
		},
		mongo.IndexModel{
			Keys: bson.D{{Key: "refreshDigest", Value: 1}},
			Options: options.Index().SetName("sessions_refresh_digest_key").SetUnique(true).
				SetPartialFilterExpression(bson.D{{Key: "refreshDigest", Value: bson.D{{Key: "$type", Value: "binData"}}}}),
		},
	)
}
