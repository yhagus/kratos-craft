package biz

import (
	"context"
	"strings"
)

// UserCommands groups the handlers of the operations that change users.
type UserCommands struct {
	Create CreateUserHandler
	Update UpdateUserHandler
	Delete DeleteUserHandler
}

// NewUserCommands builds the user command handlers on one repository.
// Handlers that change a user's password, roles or existence end the
// affected sessions through auth.
func NewUserCommands(repo UserRepo, auth SessionDenier, audit *Auditor) UserCommands {
	return UserCommands{
		Create: CreateUserHandler{Repo: repo, Audit: audit},
		Update: UpdateUserHandler{Repo: repo, Auth: auth, Audit: audit},
		Delete: DeleteUserHandler{Repo: repo, Auth: auth, Audit: audit},
	}
}

// CreateUser asks for a user with a password and role assignments.
type CreateUser struct {
	User     User
	Password string
	RoleIDs  []string
}

// CreateUserHandler creates users.
type CreateUserHandler struct {
	Repo  UserRepo
	Audit *Auditor
}

// Handle stores the user and returns its profile. It fails with
// UnknownRole for a role that does not exist.
func (h CreateUserHandler) Handle(ctx context.Context, cmd CreateUser) (_ Profile, err error) {
	event := AuditEvent{Action: AuditUserCreate, TargetType: TargetUser, Details: map[string]any{"role_ids": cmd.RoleIDs, "email_verified": cmd.User.EmailVerified}}
	defer func() { h.Audit.Result(ctx, event, err) }()
	u, err := newUser(cmd.User, cmd.Password)
	event.TargetID = u.ID
	if err != nil {
		return Profile{}, err
	}
	return h.Repo.CreateUser(ctx, u, cmd.RoleIDs)
}

// UpdateUser asks to change the fields Patch sets on the user with ID, and
// its password when Password is set.
type UpdateUser struct {
	ID       string
	Patch    UserPatch
	Password *string
}

// UpdateUserHandler updates users.
type UpdateUserHandler struct {
	Repo  UserRepo
	Auth  SessionDenier
	Audit *Auditor
}

// Handle applies the change, ends the sessions the repository reports as
// affected and returns the updated profile.
func (h UpdateUserHandler) Handle(ctx context.Context, cmd UpdateUser) (_ Profile, err error) {
	event := AuditEvent{Action: AuditUserUpdate, TargetType: TargetUser, TargetID: cmd.ID, Details: userPatchDetails(cmd.Patch, cmd.Password != nil)}
	defer func() { h.Audit.Result(ctx, event, err) }()
	patch := cmd.Patch
	if err := hashPatchPassword(&patch, cmd.Password); err != nil {
		return Profile{}, err
	}
	p, ids, err := h.Repo.UpdateUser(ctx, cmd.ID, patch)
	if err != nil {
		return Profile{}, err
	}
	return p, denySessions(ctx, h.Auth, ids)
}

// DeleteUser asks the user ActorID to delete the user ID.
type DeleteUser struct {
	ActorID, ID string
}

// DeleteUserHandler deletes users.
type DeleteUserHandler struct {
	Repo  UserRepo
	Auth  SessionDenier
	Audit *Auditor
}

// Handle deletes the user and ends its sessions. It fails with
// CannotDeleteSelf when the actor names itself.
func (h DeleteUserHandler) Handle(ctx context.Context, cmd DeleteUser) (err error) {
	event := AuditEvent{Action: AuditUserDelete, TargetType: TargetUser, TargetID: cmd.ID}
	defer func() { h.Audit.Result(ctx, event, err) }()
	if strings.EqualFold(cmd.ActorID, cmd.ID) {
		return CannotDeleteSelf
	}
	ids, err := h.Repo.DeleteUser(ctx, cmd.ID)
	if err != nil {
		return err
	}
	return denySessions(ctx, h.Auth, ids)
}
