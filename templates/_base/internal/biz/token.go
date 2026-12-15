package biz

import (
	"context"
	"crypto/sha256"
	"time"
)

// TokenPurpose names what a mailed single-use token lets its holder do.
type TokenPurpose string

const (
	PurposeEmailVerification TokenPurpose = "email_verification"
	PurposePasswordReset     TokenPurpose = "password_reset"
)

// InvalidToken rejects unknown, expired and already used single-use tokens.
const InvalidToken Failure = "AUTH_INVALID_TOKEN"

// OneTimeToken is the stored form of a single-use token: only its SHA-256
// digest, never the token itself.
type OneTimeToken struct {
	Digest    []byte
	UserID    string
	Purpose   TokenPurpose
	ExpiresAt time.Time
}

// TokenWriter stores and redeems single-use tokens inside the caller's
// business transaction. Data packages give it to producers together with
// their business writer, as they do OutboxWriter.
//
// Transactions lock a user's row before its tokens, never the reverse, so
// concurrent issuing and redeeming queue up instead of deadlocking.
// RedeemToken keeps that order itself; callers of IssueToken lock the user
// first.
type TokenWriter interface {
	// ReplaceTokens deletes the user's tokens with t's purpose and stores t.
	ReplaceTokens(ctx context.Context, t OneTimeToken) error
	// FindToken returns the token with digest and purpose, expired or not,
	// without locking or spending it. found is false when no such token
	// exists.
	FindToken(ctx context.Context, purpose TokenPurpose, digest []byte) (t OneTimeToken, found bool, err error)
	// TakeToken deletes the token with digest and purpose and returns it,
	// expired or not. found is false when no such token exists.
	TakeToken(ctx context.Context, purpose TokenPurpose, digest []byte) (t OneTimeToken, found bool, err error)
}

// TokenReader checks single-use tokens without spending them.
type TokenReader interface {
	// TokenActive reports whether an unexpired token with digest and purpose exists at now.
	TokenActive(ctx context.Context, purpose TokenPurpose, digest []byte, now time.Time) (bool, error)
}

// IssueToken stores a new single-use token for userID that expires after
// ttl, voiding the user's earlier tokens with the same purpose. It returns
// the token to mail and its expiry. Call it with the user locked or just
// inserted.
func IssueToken(ctx context.Context, w TokenWriter, userID string, purpose TokenPurpose, ttl time.Duration) (string, time.Time, error) {
	token, digest := NewOpaqueToken()
	expiresAt := time.Now().UTC().Add(ttl)
	err := w.ReplaceTokens(ctx, OneTimeToken{Digest: digest, UserID: userID, Purpose: purpose, ExpiresAt: expiresAt})
	return token, expiresAt, err
}

// TokenRedeemer spends single-use tokens inside a transaction that can also
// lock the users they were issued to.
type TokenRedeemer interface {
	TokenWriter
	// LockUser returns the user with id, locked until the transaction ends.
	// found is false when there is none.
	LockUser(ctx context.Context, id string) (u User, found bool, err error)
}

// RedeemToken spends raw and returns the ID of the user it was issued to,
// leaving that user locked until the caller's transaction ends. It returns
// InvalidToken when raw is unknown, used or expired. The token is spent only
// if the caller's transaction commits.
func RedeemToken(ctx context.Context, w TokenRedeemer, purpose TokenPurpose, raw string) (string, error) {
	digest := sha256.Sum256([]byte(raw))
	t, found, err := w.FindToken(ctx, purpose, digest[:])
	if err != nil {
		return "", err
	}
	if !found {
		return "", InvalidToken
	}
	// Lock the owner before spending the token, the order issuing takes.
	_, found, err = w.LockUser(ctx, t.UserID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", InvalidToken
	}
	// A concurrent redeemer may have spent the token while this one waited.
	t, found, err = w.TakeToken(ctx, purpose, digest[:])
	if err != nil {
		return "", err
	}
	if !found || !time.Now().Before(t.ExpiresAt) {
		return "", InvalidToken
	}
	return t.UserID, nil
}

// mailPurposes maps each mail kind that carries a single-use token to that
// token's purpose.
var mailPurposes = map[string]TokenPurpose{
	MailVerifyEmail:   PurposeEmailVerification,
	MailResetPassword: PurposePasswordReset,
}

// TokenLinks tells mail senders whether a mailed token can still be
// redeemed, so links that were used or replaced are never sent.
type TokenLinks struct{ Store TokenReader }

// LinkValid reports whether token, mailed as kind, is still active. Kinds
// without a token purpose are always valid.
func (l TokenLinks) LinkValid(ctx context.Context, kind, token string) (bool, error) {
	purpose, ok := mailPurposes[kind]
	if !ok {
		return true, nil
	}
	digest := sha256.Sum256([]byte(token))
	return l.Store.TokenActive(ctx, purpose, digest[:], time.Now())
}
