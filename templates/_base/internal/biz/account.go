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
	// MarkEmailVerified records that the user proved ownership of their email.
	MarkEmailVerified(ctx context.Context, userID string) error
	// Profile returns the user's current profile.
	Profile(ctx context.Context, userID string) (Profile, error)
}

// AccountUseCase registers accounts and proves ownership of their email
// addresses with mailed single-use links.
type AccountUseCase struct {
	Store  AccountStore
	Outbox *Outbox
	// VerifyOnRegister mails a verification link to every new account.
	// Resending and verifying work either way.
	VerifyOnRegister bool
	VerificationTTL  time.Duration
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

// mailVerification issues a verification token for u and records its mail.
func (uc AccountUseCase) mailVerification(ctx context.Context, w AccountWriter, u User) error {
	token, expiresAt, err := IssueToken(ctx, w, u.ID, PurposeEmailVerification, uc.VerificationTTL)
	if err != nil {
		return err
	}
	_, err = uc.Outbox.Record(ctx, w, NewMail(MailVerifyEmail, MailPayload{To: u.Email, Name: u.Name, Token: token}, expiresAt))
	return err
}
