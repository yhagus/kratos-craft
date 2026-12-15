package biz

import (
	"context"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
)

// DefaultRole is the system role every self-registered account receives.
const DefaultRole = "user"

// AccountStore runs self-service account changes in one transaction each.
type AccountStore interface {
	WithAccountTransaction(context.Context, func(AccountWriter) error) error
}

// AccountWriter changes accounts, their single-use tokens and their mail
// inside one transaction.
type AccountWriter interface {
	OutboxWriter
	TokenWriter
	// InsertUser stores u with the role named role. It returns
	// Failure("USER_EMAIL_TAKEN") when the email is in use.
	InsertUser(ctx context.Context, u User, role string) error
	// LockUserByEmail returns the user with the normalized email, locked until
	// the transaction ends. found is false when there is none.
	LockUserByEmail(ctx context.Context, email string) (u User, found bool, err error)
	// LockUser returns the user with id, locked until the transaction ends.
	// found is false when there is none.
	LockUser(ctx context.Context, id string) (u User, found bool, err error)
	// MarkEmailVerified records that the user proved ownership of their email.
	MarkEmailVerified(ctx context.Context, userID string) error
	// SetPasswordDigest replaces the user's password digest.
	SetPasswordDigest(ctx context.Context, userID, digest string) error
	// RevokeSessions revokes the user's active sessions except the one with
	// ID except, which may be empty, and returns the revoked session IDs.
	RevokeSessions(ctx context.Context, userID, except string) ([]string, error)
	// Profile returns the user's current profile.
	Profile(ctx context.Context, userID string) (Profile, error)
}

// InvalidCurrentPassword rejects a password change whose current password is wrong.
const InvalidCurrentPassword Failure = "AUTH_INVALID_CURRENT_PASSWORD"

// AccountUseCase registers accounts, proves ownership of their email
// addresses and recovers or changes their passwords, using mailed
// single-use links.
type AccountUseCase struct {
	Store  AccountStore
	Outbox *Outbox
	// Auth denies revoked sessions' access tokens.
	Auth *AuthUseCase
	// VerifyOnRegister mails a verification link to every new account.
	// Resending and verifying work either way.
	VerifyOnRegister bool
	VerificationTTL  time.Duration
	ResetTTL         time.Duration
	Audit            *Auditor
}

// Register creates an unverified account with the default role and, when
// VerifyOnRegister is set, its verification mail, all in one transaction.
func (uc AccountUseCase) Register(ctx context.Context, email, password, name string) (Profile, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Profile{}, err
	}
	digest, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return Profile{}, err
	}
	u := User{ID: id.String(), Email: NormalizeEmail(email), Name: name, PasswordDigest: digest}
	var profile Profile
	err = uc.Store.WithAccountTransaction(ctx, func(w AccountWriter) error {
		if err := w.InsertUser(ctx, u, DefaultRole); err != nil {
			return err
		}
		if uc.VerifyOnRegister {
			if err := uc.mailVerification(ctx, w, u); err != nil {
				return err
			}
		}
		var err error
		profile, err = w.Profile(ctx, u.ID)
		return err
	})
	return profile, err
}

// ResendVerification mails a new verification link, voiding earlier ones,
// when email belongs to an unverified account, and silently does nothing
// otherwise so callers cannot probe for accounts.
func (uc AccountUseCase) ResendVerification(ctx context.Context, email string) error {
	return uc.Store.WithAccountTransaction(ctx, func(w AccountWriter) error {
		u, found, err := w.LockUserByEmail(ctx, NormalizeEmail(email))
		if err != nil || !found || u.EmailVerified {
			return err
		}
		return uc.mailVerification(ctx, w, u)
	})
}

// VerifyEmail spends a verification token and marks its account verified.
// It returns InvalidToken for unknown, used or expired tokens.
func (uc AccountUseCase) VerifyEmail(ctx context.Context, token string) error {
	return uc.Store.WithAccountTransaction(ctx, func(w AccountWriter) error {
		userID, err := RedeemToken(ctx, w, PurposeEmailVerification, token)
		if err != nil {
			return err
		}
		return w.MarkEmailVerified(ctx, userID)
	})
}

// ForgotPassword mails a password reset link, voiding earlier ones, when
// email belongs to an account, and silently does nothing otherwise so callers
// cannot probe for accounts.
func (uc AccountUseCase) ForgotPassword(ctx context.Context, email string) (err error) {
	event := AuditEvent{Action: AuditPasswordResetRequest}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	return uc.Store.WithAccountTransaction(ctx, func(w AccountWriter) error {
		u, found, err := w.LockUserByEmail(ctx, NormalizeEmail(email))
		if err != nil || !found {
			return err
		}
		event.TargetType, event.TargetID = TargetUser, u.ID
		token, expiresAt, err := IssueToken(ctx, w, u.ID, PurposePasswordReset, uc.ResetTTL)
		if err != nil {
			return err
		}
		_, err = uc.Outbox.Record(ctx, w, NewMail(MailResetPassword, MailPayload{To: u.Email, Name: u.Name, Token: token}, expiresAt))
		return err
	})
}

// ResetPassword spends a password reset token, sets its account's password,
// marks the email verified, since the link proves ownership of the mailbox,
// and revokes every session. It returns InvalidToken for unknown, used or
// expired tokens.
func (uc AccountUseCase) ResetPassword(ctx context.Context, token, password string) (err error) {
	event := AuditEvent{Action: AuditPasswordReset}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	digest, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return err
	}
	var revoked []string
	err = uc.Store.WithAccountTransaction(ctx, func(w AccountWriter) error {
		userID, err := RedeemToken(ctx, w, PurposePasswordReset, token)
		if err != nil {
			return err
		}
		event.TargetType, event.TargetID = TargetUser, userID
		// RedeemToken locked the user row, which serializes with a concurrent
		// login, so the revocation below also covers a session it just created.
		if err := w.SetPasswordDigest(ctx, userID, digest); err != nil {
			return err
		}
		if err := w.MarkEmailVerified(ctx, userID); err != nil {
			return err
		}
		revoked, err = w.RevokeSessions(ctx, userID, "")
		event.Details = map[string]any{"revoked_sessions": len(revoked)}
		return err
	})
	if err != nil {
		return err
	}
	return uc.deny(ctx, revoked)
}

// ChangePassword replaces the signed-in user's password after checking the
// current one, revokes their other sessions and mails them a notice. It
// returns InvalidCurrentPassword when current is wrong.
func (uc AccountUseCase) ChangePassword(ctx context.Context, id Identity, current, next string) (err error) {
	event := AuditEvent{Action: AuditPasswordChange, TargetType: TargetUser, TargetID: id.Profile.ID}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	digest, err := argon2id.CreateHash(next, argon2id.DefaultParams)
	if err != nil {
		return err
	}
	var revoked []string
	err = uc.Store.WithAccountTransaction(ctx, func(w AccountWriter) error {
		// Holding the lock while comparing keeps a concurrent change or login
		// from acting on the password being replaced.
		u, found, err := w.LockUser(ctx, id.Profile.ID)
		if err != nil {
			return err
		}
		if !found {
			return Unauthenticated
		}
		valid, err := argon2id.ComparePasswordAndHash(current, u.PasswordDigest)
		if err != nil {
			return err
		}
		if !valid {
			return InvalidCurrentPassword
		}
		if err := w.SetPasswordDigest(ctx, u.ID, digest); err != nil {
			return err
		}
		revoked, err = w.RevokeSessions(ctx, u.ID, id.SessionID)
		if err != nil {
			return err
		}
		event.Details = map[string]any{"revoked_sessions": len(revoked)}
		_, err = uc.Outbox.Record(ctx, w, NewMail(MailPasswordChanged, MailPayload{To: u.Email, Name: u.Name}, time.Time{}))
		return err
	})
	if err != nil {
		return err
	}
	return uc.deny(ctx, revoked)
}

// deny stops the access tokens of revoked sessions at once.
func (uc AccountUseCase) deny(ctx context.Context, sessions []string) error {
	for _, sid := range sessions {
		if err := uc.Auth.Deny(ctx, sid); err != nil {
			return err
		}
	}
	return nil
}

// mailVerification issues a verification token for u and records its mail.
func (uc AccountUseCase) mailVerification(ctx context.Context, w AccountWriter, u User) error {
	token, expiresAt, err := IssueToken(ctx, w, u.ID, PurposeEmailVerification, uc.VerificationTTL)
	if err != nil {
		return err
	}
	_, err = uc.Outbox.Record(ctx, w, NewMail(MailVerifyEmail, MailPayload{To: u.Email, Name: u.Name, Token: token}, expiresAt))
	return err
}
