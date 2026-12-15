package biz

import (
	"context"
	"strings"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
)

const UnknownRole Failure = "UNKNOWN_ROLE"

type UserRepo interface {
	Profile(context.Context, string) (Profile, error)
	List(context.Context, string, int, int) ([]Profile, int64, error)
	Create(context.Context, User, []string) (Profile, error)
	Update(context.Context, string, UserPatch) (Profile, []string, error)
	Delete(context.Context, string) ([]string, error)
}

type UserPatch struct {
	Email, Name    *string
	EmailVerified  *bool
	RoleIDs        *[]string
	PasswordDigest string
}

type UserUsecase struct {
	Repo  UserRepo
	Auth  *AuthUseCase
	Audit *Auditor
}

func (uc UserUsecase) Create(ctx context.Context, u User, password string, roles []string) (_ Profile, err error) {
	event := AuditEvent{Action: AuditUserCreate, TargetType: TargetUser, Details: map[string]any{"role_ids": roles, "email_verified": u.EmailVerified}}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	id, err := uuid.NewV7()
	if err != nil {
		return Profile{}, err
	}
	u.ID = id.String()
	event.TargetID = u.ID
	u.Email = NormalizeEmail(u.Email)
	u.PasswordDigest, err = argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return Profile{}, err
	}
	return uc.Repo.Create(ctx, u, roles)
}

func (uc UserUsecase) Update(ctx context.Context, id string, patch UserPatch, password *string) (_ Profile, err error) {
	event := AuditEvent{Action: AuditUserUpdate, TargetType: TargetUser, TargetID: id, Details: userPatchDetails(patch, password != nil)}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	if password != nil {
		digest, err := argon2id.CreateHash(*password, argon2id.DefaultParams)
		if err != nil {
			return Profile{}, err
		}
		patch.PasswordDigest = digest
	}
	p, ids, err := uc.Repo.Update(ctx, id, patch)
	if err != nil {
		return Profile{}, err
	}
	return p, uc.denySessions(ctx, ids)
}

func (uc UserUsecase) Delete(ctx context.Context, actor, id string) (err error) {
	event := AuditEvent{Action: AuditUserDelete, TargetType: TargetUser, TargetID: id}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	if strings.EqualFold(actor, id) {
		return Failure("USER_CANNOT_DELETE_SELF")
	}
	ids, err := uc.Repo.Delete(ctx, id)
	if err != nil {
		return err
	}
	return uc.denySessions(ctx, ids)
}

func (uc UserUsecase) denySessions(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if err := uc.Auth.Deny(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// userPatchDetails names the fields patch changes for the audit trail,
// with the assigned role IDs but no other values.
func userPatchDetails(patch UserPatch, password bool) map[string]any {
	var changed []string
	for _, f := range []struct {
		name string
		set  bool
	}{{"email", patch.Email != nil}, {"name", patch.Name != nil}, {"email_verified", patch.EmailVerified != nil}, {"roles", patch.RoleIDs != nil}, {"password", password}} {
		if f.set {
			changed = append(changed, f.name)
		}
	}
	details := map[string]any{"changed": changed}
	if patch.RoleIDs != nil {
		details["role_ids"] = *patch.RoleIDs
	}
	return details
}
