package biz

import (
	"context"
	"strings"
)

type UserUsecase struct {
	Repo  UserRepo
	Auth  SessionDenier
	Audit *Auditor
}

func (uc UserUsecase) Create(ctx context.Context, u User, password string, roles []string) (_ Profile, err error) {
	event := AuditEvent{Action: AuditUserCreate, TargetType: TargetUser, Details: map[string]any{"role_ids": roles, "email_verified": u.EmailVerified}}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	u, err = newUser(u, password)
	event.TargetID = u.ID
	if err != nil {
		return Profile{}, err
	}
	return uc.Repo.CreateUser(ctx, u, roles)
}

func (uc UserUsecase) Update(ctx context.Context, id string, patch UserPatch, password *string) (_ Profile, err error) {
	event := AuditEvent{Action: AuditUserUpdate, TargetType: TargetUser, TargetID: id, Details: userPatchDetails(patch, password != nil)}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	if err := hashPatchPassword(&patch, password); err != nil {
		return Profile{}, err
	}
	p, ids, err := uc.Repo.UpdateUser(ctx, id, patch)
	if err != nil {
		return Profile{}, err
	}
	return p, denySessions(ctx, uc.Auth, ids)
}

func (uc UserUsecase) Delete(ctx context.Context, actor, id string) (err error) {
	event := AuditEvent{Action: AuditUserDelete, TargetType: TargetUser, TargetID: id}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	if strings.EqualFold(actor, id) {
		return CannotDeleteSelf
	}
	ids, err := uc.Repo.DeleteUser(ctx, id)
	if err != nil {
		return err
	}
	return denySessions(ctx, uc.Auth, ids)
}
