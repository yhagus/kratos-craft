package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// upAuditEvents stores security events for investigation. They outlive the
// users, sessions and roles they name. Details hold only safe values such as
// permission names and role IDs, never credentials.
func upAuditEvents(ctx context.Context, db *mongo.Database) error {
	return createCollection(ctx, db, "audit_events",
		mongo.IndexModel{
			Keys:    bson.D{{Key: "occurredAt", Value: 1}},
			Options: options.Index().SetName("audit_events_occurred_idx"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "actorId", Value: 1}, {Key: "occurredAt", Value: 1}},
			Options: options.Index().SetName("audit_events_actor_idx"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "targetType", Value: 1}, {Key: "targetId", Value: 1}, {Key: "occurredAt", Value: 1}},
			Options: options.Index().SetName("audit_events_target_idx"),
		},
	)
}
