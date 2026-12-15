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
	Repo UserRepo
	Auth *AuthUseCase
}

func (uc UserUsecase) Create(ctx context.Context, u User, password string, roles []string) (Profile, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Profile{}, err
	}
	u.ID = id.String()
	u.Email = NormalizeEmail(u.Email)
	u.PasswordDigest, err = argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return Profile{}, err
	}
	return uc.Repo.Create(ctx, u, roles)
}

func (uc UserUsecase) Update(ctx context.Context, id string, patch UserPatch, password *string) (Profile, error) {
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

func (uc UserUsecase) Delete(ctx context.Context, actor, id string) error {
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
