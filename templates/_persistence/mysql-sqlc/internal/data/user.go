package data

import (
	"context"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

type userRepo struct{ *Store }

func NewUserRepo(s *Store) biz.UserRepo { return userRepo{s} }

func (r userRepo) List(ctx context.Context, search string, offset, limit int) ([]biz.Profile, int64, error) {
	count, err := r.q.CountUsers(ctx, sqlcdb.CountUsersParams{Search: search})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.q.ListUsers(ctx, sqlcdb.ListUsersParams{Search: search, Offset: int32(offset), Limit: int32(limit)})
	if err != nil {
		return nil, 0, err
	}
	users := make([]biz.User, len(rows))
	for i, row := range rows {
		users[i] = biz.User{ID: row.ID, Email: row.Email, Name: row.Name, EmailVerified: row.EmailVerified, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
	}
	profiles, err := loadProfiles(ctx, r.q, users)
	return profiles, count, err
}

// profile reads the user without its password digest, with roles and
// permissions.
func profile(ctx context.Context, q *sqlcdb.Queries, id string) (biz.Profile, error) {
	row, err := q.UserProfile(ctx, id)
	if err != nil {
		return biz.Profile{}, notFound(err)
	}
	u := biz.User{ID: row.ID, Email: row.Email, Name: row.Name, EmailVerified: row.EmailVerified, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
	profiles, err := loadProfiles(ctx, q, []biz.User{u})
	if err != nil {
		return biz.Profile{}, err
	}
	return profiles[0], nil
}

// loadProfiles adds the roles and permissions of users in two queries.
func loadProfiles(ctx context.Context, q *sqlcdb.Queries, users []biz.User) ([]biz.Profile, error) {
	profiles := make([]biz.Profile, len(users))
	if len(users) == 0 {
		return profiles, nil
	}
	ids := make([]string, len(users))
	index := make(map[string]int, len(users))
	for i, u := range users {
		profiles[i].User = u
		ids[i] = u.ID
		index[u.ID] = i
	}
	roles, err := q.UserRoles(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range roles {
		p := &profiles[index[r.UserID]]
		p.Roles = append(p.Roles, biz.Role{ID: r.ID, Name: r.Name})
	}
	grants, err := q.UserPermissions(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, g := range grants {
		p := &profiles[index[g.UserID]]
		p.Permissions = append(p.Permissions, g.Permission)
	}
	return profiles, nil
}

func userError(err error) error {
	if uniqueViolation(err) {
		return biz.Failure("USER_EMAIL_TAKEN")
	}
	return notFound(err)
}

func replaceRoles(ctx context.Context, q *sqlcdb.Queries, id string, roles []string) error {
	if err := q.RemoveUserRoles(ctx, id); err != nil {
		return err
	}
	if len(roles) == 0 {
		return nil
	}
	added, err := q.AddUserRoles(ctx, sqlcdb.AddUserRolesParams{UserID: id, RoleIds: roles})
	if err != nil {
		return err
	}
	if added != int64(len(roles)) {
		return biz.UnknownRole
	}
	return nil
}

func (r userRepo) Create(ctx context.Context, u biz.User, roles []string) (biz.Profile, error) {
	var created biz.Profile
	err := r.inTx(ctx, func(q *sqlcdb.Queries) error {
		err := q.InsertUser(ctx, sqlcdb.InsertUserParams{ID: u.ID, Email: u.Email, Name: u.Name, PasswordDigest: u.PasswordDigest, EmailVerified: u.EmailVerified})
		if err != nil {
			return userError(err)
		}
		if err := replaceRoles(ctx, q, u.ID, roles); err != nil {
			return err
		}
		created, err = profile(ctx, q, u.ID)
		return err
	})
	return created, err
}

func (r userRepo) Update(ctx context.Context, id string, p biz.UserPatch) (biz.Profile, []string, error) {
	var updated biz.Profile
	var revoked []string
	err := r.inTx(ctx, func(q *sqlcdb.Queries) error {
		// MySQL reports only changed rows, so the lock tells a missing user
		// from an unchanged one.
		if _, err := q.LockUser(ctx, id); err != nil {
			return userError(err)
		}
		err := q.UpdateUser(ctx, sqlcdb.UpdateUserParams{ID: id, Email: p.Email, Name: p.Name,
			EmailVerified: p.EmailVerified, PasswordDigest: optional(p.PasswordDigest)})
		if err != nil {
			return userError(err)
		}
		if p.RoleIDs != nil {
			if err := replaceRoles(ctx, q, id, *p.RoleIDs); err != nil {
				return err
			}
		}
		if p.PasswordDigest != "" {
			if revoked, err = revokeUserSessions(ctx, q, id); err != nil {
				return err
			}
		}
		updated, err = profile(ctx, q, id)
		return err
	})
	return updated, revoked, err
}

func (r userRepo) Delete(ctx context.Context, id string) ([]string, error) {
	var revoked []string
	err := r.inTx(ctx, func(q *sqlcdb.Queries) error {
		if _, err := q.LockUser(ctx, id); err != nil {
			return userError(err)
		}
		var err error
		if revoked, err = revokeUserSessions(ctx, q, id); err != nil {
			return err
		}
		return q.DeleteUser(ctx, id)
	})
	return revoked, err
}
