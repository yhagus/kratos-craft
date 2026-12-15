package data

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"example.com/starter/internal/biz"
)

// session is one sign-in. A live session holds its current refresh digest;
// revoking it records revokedAt and removes the digest.
type session struct {
	ID            string     `bson:"_id"`
	UserID        string     `bson:"userId"`
	UserAgent     *string    `bson:"userAgent,omitempty"`
	IP            *string    `bson:"ip,omitempty"`
	CreatedAt     time.Time  `bson:"createdAt"`
	LastUsedAt    time.Time  `bson:"lastUsedAt"`
	ExpiresAt     time.Time  `bson:"expiresAt"`
	RevokedAt     *time.Time `bson:"revokedAt,omitempty"`
	RefreshDigest []byte     `bson:"refreshDigest,omitempty"`
}

func sessionRow(s biz.Session) session {
	return session{ID: s.ID, UserID: s.UserID, UserAgent: s.UserAgent, IP: s.IP,
		CreatedAt: s.CreatedAt, LastUsedAt: s.LastUsedAt, ExpiresAt: s.ExpiresAt,
		RevokedAt: s.RevokedAt, RefreshDigest: s.RefreshDigest}
}

func (row session) entity() biz.Session {
	return biz.Session{ID: row.ID, UserID: row.UserID, UserAgent: row.UserAgent, IP: row.IP,
		CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt, ExpiresAt: row.ExpiresAt,
		RevokedAt: row.RevokedAt, RefreshDigest: row.RefreshDigest}
}

// spentRefreshToken is a rotated refresh digest, kept to detect reuse.
type spentRefreshToken struct {
	Digest    []byte `bson:"_id"`
	SessionID string `bson:"sessionId"`
}

func (s *Store) Credentials(ctx context.Context, email string) (biz.User, error) {
	var u user
	err := s.collection(usersCollection).FindOne(ctx, bson.D{{Key: "email", Value: email}}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return biz.User{}, nil
	}
	return u.entity(), err
}

// CreateSession rechecks the credentials after Argon2id. Claiming the user
// serializes the insertion with password changes and deletion.
func (s *Store) CreateSession(ctx context.Context, session biz.Session, expected biz.User) (bool, error) {
	var created bool
	err := s.transaction(ctx, func(ctx context.Context) error {
		created = false
		var current user
		err := s.collection(usersCollection).FindOneAndUpdate(ctx, bson.D{{Key: "_id", Value: session.UserID}}, lock, returnAfter).Decode(&current)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil
		}
		if err != nil {
			return err
		}
		// Verifying the email meanwhile cannot invalidate the checked credentials.
		unverified := expected.EmailVerified && !current.EmailVerified
		if current.PasswordDigest != expected.PasswordDigest || current.Email != expected.Email || unverified {
			return nil
		}
		if _, err := s.collection(sessionsCollection).InsertOne(ctx, sessionRow(session)); err != nil {
			return err
		}
		created = true
		return nil
	})
	return created, err
}

// liveSessions matches the user's sessions that are neither revoked nor expired.
func liveSessions(userID string) bson.D {
	return bson.D{{Key: "userId", Value: userID}, {Key: "revokedAt", Value: nil},
		{Key: "expiresAt", Value: bson.D{{Key: "$gt", Value: time.Now().UTC()}}}}
}

func (s *Store) ActiveSession(ctx context.Context, userID, sid string) (bool, error) {
	filter := append(liveSessions(userID), bson.E{Key: "_id", Value: sid})
	count, err := s.collection(sessionsCollection).CountDocuments(ctx, filter)
	return count == 1, err
}

// revoke ends sessions: it records the time and drops the refresh digest.
func revoke() bson.D {
	return bson.D{
		{Key: "$set", Value: bson.D{{Key: "revokedAt", Value: time.Now().UTC()}}},
		{Key: "$unset", Value: bson.D{{Key: "refreshDigest", Value: ""}}},
	}
}

func (s *Store) RevokeSession(ctx context.Context, userID, sid string) (bool, error) {
	result, err := s.collection(sessionsCollection).UpdateOne(ctx,
		bson.D{{Key: "_id", Value: sid}, {Key: "userId", Value: userID}, {Key: "revokedAt", Value: nil}}, revoke())
	if err != nil {
		return false, err
	}
	return result.ModifiedCount == 1, nil
}

// RotateRefresh replaces the session's refresh digest and keeps the old one
// as spent. Presenting a spent digest revokes its session. Of two concurrent
// rotations of one digest, the second conflicts, retries after the first
// commits, and then finds the digest spent.
func (s *Store) RotateRefresh(ctx context.Context, digest []byte, rotate func(*biz.Session) error) (string, error) {
	var revoked string
	err := s.transaction(ctx, func(ctx context.Context) error {
		revoked = ""
		t := tx{s, ctx}
		var row session
		err := t.collection(sessionsCollection).FindOneAndUpdate(ctx, bson.D{{Key: "refreshDigest", Value: digest}}, lock, returnAfter).Decode(&row)
		if errors.Is(err, mongo.ErrNoDocuments) {
			var spent spentRefreshToken
			err := t.collection(spentRefreshTokensCollection).FindOne(ctx, bson.D{{Key: "_id", Value: digest}}).Decode(&spent)
			if errors.Is(err, mongo.ErrNoDocuments) {
				return nil
			}
			if err != nil {
				return err
			}
			ids, err := revokeSessions(ctx, t, bson.D{{Key: "_id", Value: spent.SessionID}})
			if len(ids) > 0 {
				revoked = ids[0]
			}
			return err
		}
		if err != nil {
			return err
		}
		updated := row.entity()
		if err := rotate(&updated); err != nil {
			return err
		}
		if _, err := t.collection(spentRefreshTokensCollection).InsertOne(ctx, spentRefreshToken{Digest: digest, SessionID: row.ID}); err != nil {
			return err
		}
		_, err = t.collection(sessionsCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: row.ID}},
			bson.D{{Key: "$set", Value: bson.D{
				{Key: "refreshDigest", Value: updated.RefreshDigest},
				{Key: "lastUsedAt", Value: updated.LastUsedAt},
				{Key: "expiresAt", Value: updated.ExpiresAt},
			}}})
		return err
	})
	return revoked, err
}

func (s *Store) Sessions(ctx context.Context, userID string) ([]biz.Session, error) {
	cursor, err := s.collection(sessionsCollection).Find(ctx, liveSessions(userID), options.Find().
		SetProjection(bson.D{{Key: "refreshDigest", Value: 0}}).
		SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}))
	if err != nil {
		return nil, err
	}
	var rows []session
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	sessions := make([]biz.Session, len(rows))
	for i, row := range rows {
		sessions[i] = row.entity()
	}
	return sessions, nil
}

func (s *Store) RevokeOtherSessions(ctx context.Context, userID, except string) ([]string, error) {
	var ids []string
	err := s.transaction(ctx, func(ctx context.Context) error {
		var err error
		ids, err = revokeSessions(ctx, tx{s, ctx}, othersOf(userID, except))
		return err
	})
	return ids, err
}

// othersOf matches the user's sessions except the one with ID except.
func othersOf(userID, except string) bson.D {
	return bson.D{{Key: "userId", Value: userID}, {Key: "_id", Value: bson.D{{Key: "$ne", Value: except}}}}
}

// sessionIDs returns the IDs of the sessions matching filter, never nil.
func sessionIDs(ctx context.Context, t tx, filter bson.D) ([]string, error) {
	cursor, err := t.collection(sessionsCollection).Find(ctx, filter, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID string `bson:"_id"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids, nil
}

// revokeSessions revokes the unrevoked sessions matching filter and returns
// their IDs. Call it inside a transaction, so the sessions it reads are the
// ones it revokes.
func revokeSessions(ctx context.Context, t tx, filter bson.D) ([]string, error) {
	filter = append(filter, bson.E{Key: "revokedAt", Value: nil})
	ids, err := sessionIDs(ctx, t, filter)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	_, err = t.collection(sessionsCollection).UpdateMany(ctx,
		bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}, {Key: "revokedAt", Value: nil}}, revoke())
	return ids, err
}
