package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// upOutboxEvents stores encrypted mail committed with the business change
// that caused it, until its delivery finishes.
func upOutboxEvents(ctx context.Context, db *mongo.Database) error {
	return createCollection(ctx, db, "outbox_events",
		// The dispatcher looks up due events by state.
		mongo.IndexModel{
			Keys:    bson.D{{Key: "state", Value: 1}, {Key: "availableAt", Value: 1}},
			Options: options.Index().SetName("outbox_events_due_idx"),
		},
		// Purging finds finished events by age.
		mongo.IndexModel{
			Keys:    bson.D{{Key: "state", Value: 1}, {Key: "updatedAt", Value: 1}},
			Options: options.Index().SetName("outbox_events_finished_idx"),
		},
	)
}
