package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// upUsers stores accounts, unique by normalized email, with the IDs of
// their roles in roleIds.
func upUsers(ctx context.Context, db *mongo.Database) error {
	return createCollection(ctx, db, "users",
		mongo.IndexModel{
			Keys:    bson.D{{Key: "email", Value: 1}},
			Options: options.Index().SetName("users_email_key").SetUnique(true),
		},
		// Removing a role finds its members here.
		mongo.IndexModel{
			Keys:    bson.D{{Key: "roleIds", Value: 1}},
			Options: options.Index().SetName("users_role_ids_idx"),
		},
	)
}
