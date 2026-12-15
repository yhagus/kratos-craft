package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// upRoles stores roles with their permission names, unique by name.
func upRoles(ctx context.Context, db *mongo.Database) error {
	return createCollection(ctx, db, "roles", mongo.IndexModel{
		Keys:    bson.D{{Key: "name", Value: 1}},
		Options: options.Index().SetName("roles_name_key").SetUnique(true),
	})
}
