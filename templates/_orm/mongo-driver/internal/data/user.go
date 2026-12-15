package data

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"example.com/starter/internal/biz"
)

// user is an account. RoleIDs holds its memberships in place of a join table.
type user struct {
	ID             string    `bson:"_id"`
	Email          string    `bson:"email"`
	Name           string    `bson:"name"`
	PasswordDigest string    `bson:"passwordDigest,omitempty"`
	EmailVerified  bool      `bson:"emailVerified"`
	RoleIDs        []string  `bson:"roleIds"`
	CreatedAt      time.Time `bson:"createdAt"`
	UpdatedAt      time.Time `bson:"updatedAt"`
}

func newUser(u biz.User, roleIDs []string) user {
	now := time.Now().UTC()
	if roleIDs == nil {
		roleIDs = []string{}
	}
	return user{ID: u.ID, Email: u.Email, Name: u.Name, PasswordDigest: u.PasswordDigest, EmailVerified: u.EmailVerified,
		RoleIDs: roleIDs, CreatedAt: now, UpdatedAt: now}
}

func (row user) entity() biz.User {
	return biz.User{ID: row.ID, Name: row.Name, Email: row.Email, EmailVerified: row.EmailVerified,
		PasswordDigest: row.PasswordDigest, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// withoutDigest leaves the password digest out of read users.
var withoutDigest = bson.D{{Key: "passwordDigest", Value: 0}}

type userRepo struct{ *Store }

func NewUserRepo(s *Store) biz.UserRepo { return userRepo{s} }

func (r userRepo) List(ctx context.Context, search string, offset, limit int) ([]biz.Profile, int64, error) {
	filter := bson.D{}
	if search != "" {
		pattern := bson.Regex{Pattern: regexp.QuoteMeta(search), Options: "i"}
		filter = bson.D{{Key: "$or", Value: bson.A{
			bson.D{{Key: "email", Value: pattern}}, bson.D{{Key: "name", Value: pattern}},
		}}}
	}
	users := r.collection(usersCollection)
	count, err := users.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	cursor, err := users.Find(ctx, filter, options.Find().SetProjection(withoutDigest).
		SetSort(bson.D{{Key: "email", Value: 1}}).SetSkip(int64(offset)).SetLimit(int64(limit)))
	if err != nil {
		return nil, 0, err
	}
	var rows []user
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, 0, err
	}
	profiles, err := loadProfiles(ctx, r.Store, rows)
	return profiles, count, err
}

// loadProfiles adds each user's roles, in name order, and the union of
// their permissions, in name order.
func loadProfiles(ctx context.Context, s *Store, users []user) ([]biz.Profile, error) {
	profiles := make([]biz.Profile, len(users))
	var ids []string
	for i, u := range users {
		profiles[i].User = u.entity()
		ids = append(ids, u.RoleIDs...)
	}
	if len(ids) == 0 {
		return profiles, nil
	}
	cursor, err := s.collection(rolesCollection).Find(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}},
		options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var roles []role
	if err := cursor.All(ctx, &roles); err != nil {
		return nil, err
	}
	for i, u := range users {
		p := &profiles[i]
		for _, r := range roles {
			if !slices.Contains(u.RoleIDs, r.ID) {
				continue
			}
			p.Roles = append(p.Roles, biz.Role{ID: r.ID, Name: r.Name})
			p.Permissions = append(p.Permissions, r.Permissions...)
		}
		slices.Sort(p.Permissions)
		p.Permissions = slices.Compact(p.Permissions)
	}
	return profiles, nil
}

func (s *Store) Profile(ctx context.Context, id string) (biz.Profile, error) {
	var u user
	err := s.collection(usersCollection).FindOne(ctx, bson.D{{Key: "_id", Value: id}},
		options.FindOne().SetProjection(withoutDigest)).Decode(&u)
	if err != nil {
		return biz.Profile{}, userError(err)
	}
	profiles, err := loadProfiles(ctx, s, []user{u})
	if err != nil {
		return biz.Profile{}, err
	}
	return profiles[0], nil
}

func userError(err error) error {
	if mongo.IsDuplicateKeyError(err) {
		return biz.Failure("USER_EMAIL_TAKEN")
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return biz.Failure("NOT_FOUND")
	}
	return err
}

// lockRoles claims the roles with ids for the transaction, so none is
// deleted before the membership commits. It returns biz.UnknownRole unless
// every ID names a distinct role.
func lockRoles(ctx context.Context, t tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	result, err := t.collection(rolesCollection).UpdateMany(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}, lock)
	if err != nil {
		return err
	}
	if result.MatchedCount != int64(len(ids)) {
		return biz.UnknownRole
	}
	return nil
}

func (r userRepo) Create(ctx context.Context, u biz.User, roles []string) (biz.Profile, error) {
	var profile biz.Profile
	err := r.transaction(ctx, func(ctx context.Context) error {
		t := tx{r.Store, ctx}
		if _, err := t.collection(usersCollection).InsertOne(ctx, newUser(u, roles)); err != nil {
			return userError(err)
		}
		if err := lockRoles(ctx, t, roles); err != nil {
			return err
		}
		var err error
		profile, err = r.Profile(ctx, u.ID)
		return err
	})
	return profile, err
}

func (r userRepo) Update(ctx context.Context, id string, p biz.UserPatch) (biz.Profile, []string, error) {
	var profile biz.Profile
	var revoked []string
	err := r.transaction(ctx, func(ctx context.Context) error {
		revoked = nil
		t := tx{r.Store, ctx}
		changes := bson.D{{Key: "updatedAt", Value: time.Now().UTC()}}
		if p.Email != nil {
			changes = append(changes, bson.E{Key: "email", Value: *p.Email})
		}
		if p.Name != nil {
			changes = append(changes, bson.E{Key: "name", Value: *p.Name})
		}
		if p.EmailVerified != nil {
			changes = append(changes, bson.E{Key: "emailVerified", Value: *p.EmailVerified})
		}
		if p.PasswordDigest != "" {
			changes = append(changes, bson.E{Key: "passwordDigest", Value: p.PasswordDigest})
		}
		result, err := t.collection(usersCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$set", Value: changes}})
		if err != nil {
			return userError(err)
		}
		if result.MatchedCount == 0 {
			return biz.Failure("NOT_FOUND")
		}
		if p.RoleIDs != nil {
			if err := lockRoles(ctx, t, *p.RoleIDs); err != nil {
				return err
			}
			roleIDs := slices.Clone(*p.RoleIDs)
			if roleIDs == nil {
				roleIDs = []string{}
			}
			_, err := t.collection(usersCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
				bson.D{{Key: "$set", Value: bson.D{{Key: "roleIds", Value: roleIDs}}}})
			if err != nil {
				return err
			}
		}
		if p.PasswordDigest != "" {
			revoked, err = revokeSessions(ctx, t, bson.D{{Key: "userId", Value: id}})
			if err != nil {
				return err
			}
		}
		profile, err = r.Profile(ctx, id)
		return err
	})
	return profile, revoked, err
}

// Delete removes the user with its sessions, rotated refresh tokens and
// single-use tokens, and returns the IDs of the sessions that were live.
func (r userRepo) Delete(ctx context.Context, id string) ([]string, error) {
	var live []string
	err := r.transaction(ctx, func(ctx context.Context) error {
		t := tx{r.Store, ctx}
		result, err := t.collection(usersCollection).DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
		if err != nil {
			return err
		}
		if result.DeletedCount == 0 {
			return biz.Failure("NOT_FOUND")
		}
		live, err = sessionIDs(ctx, t, bson.D{{Key: "userId", Value: id}, {Key: "revokedAt", Value: nil}})
		if err != nil {
			return err
		}
		all, err := sessionIDs(ctx, t, bson.D{{Key: "userId", Value: id}})
		if err != nil {
			return err
		}
		owned := bson.D{{Key: "userId", Value: id}}
		if _, err := t.collection(sessionsCollection).DeleteMany(ctx, owned); err != nil {
			return err
		}
		if _, err := t.collection(verificationTokensCollection).DeleteMany(ctx, owned); err != nil {
			return err
		}
		_, err = t.collection(spentRefreshTokensCollection).DeleteMany(ctx,
			bson.D{{Key: "sessionId", Value: bson.D{{Key: "$in", Value: all}}}})
		return err
	})
	return live, err
}
