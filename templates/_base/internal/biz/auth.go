package biz

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const Unauthenticated Failure = "AUTH_UNAUTHENTICATED"

type Profile struct {
	User
	Roles       []Role
	Permissions []string
}

type Session struct {
	ID, UserID                       string
	UserAgent, IP                    *string
	CreatedAt, LastUsedAt, ExpiresAt time.Time
	RevokedAt                        *time.Time
	RefreshDigest                    []byte
}

type Identity struct {
	SessionID string
	Profile   Profile
}

type AuthStore interface {
	Sessions(context.Context, string) ([]Session, error)
	RotateRefresh(context.Context, []byte, func(*Session) error) (revokedID string, err error)
	Credentials(context.Context, string) (User, error)
	Profile(context.Context, string) (Profile, error)
	CreateSession(context.Context, Session, User) (bool, error)
	ActiveSession(context.Context, string, string) (bool, error)
	RevokeSession(context.Context, string, string) (bool, error)
	RevokeOtherSessions(context.Context, string, string) ([]string, error)
}

type AuthUseCase struct {
	Store                              AuthStore
	Cache                              Cache
	Secret                             []byte
	AccessTTL, RefreshTTL, AbsoluteTTL time.Duration
	RequireVerified                    bool
}

type Tokens struct {
	Access, Refresh               string
	AccessSeconds, RefreshSeconds int
}

func NewOpaqueToken() (string, []byte) {
	b := make([]byte, 32)
	rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	digest := sha256.Sum256([]byte(token))
	return token, digest[:]
}

func (uc *AuthUseCase) Login(ctx context.Context, email, password, agent, ip string) (Profile, Tokens, error) {
	if len(uc.Secret) < 32 {
		return Profile{}, Tokens{}, Unavailable
	}
	user, err := uc.Store.Credentials(ctx, NormalizeEmail(email))
	if err != nil {
		return Profile{}, Tokens{}, Unavailable
	}
	// Spend the same Argon2id work for unknown accounts.
	var valid bool
	if user.ID == "" {
		_, err = argon2id.CreateHash(password, argon2id.DefaultParams)
	} else {
		valid, err = argon2id.ComparePasswordAndHash(password, user.PasswordDigest)
	}
	if err != nil {
		return Profile{}, Tokens{}, err
	}
	if !valid {
		return Profile{}, Tokens{}, Failure("AUTH_INVALID_CREDENTIALS")
	}
	if uc.RequireVerified && !user.EmailVerified {
		return Profile{}, Tokens{}, Failure("AUTH_EMAIL_NOT_VERIFIED")
	}
	profile, err := uc.Store.Profile(ctx, user.ID)
	if err != nil {
		return Profile{}, Tokens{}, Unavailable
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Profile{}, Tokens{}, err
	}
	now := time.Now().UTC()
	ttl := min(uc.RefreshTTL, uc.AbsoluteTTL)
	token, digest := NewOpaqueToken()
	session := Session{ID: id.String(), UserID: user.ID, CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(ttl), RefreshDigest: digest}
	if agent != "" {
		session.UserAgent = &agent
	}
	if ip != "" {
		session.IP = &ip
	}
	tokens, err := uc.IssueTokens(session, token, now)
	if err != nil {
		return Profile{}, Tokens{}, err
	}
	created, err := uc.Store.CreateSession(ctx, session, user)
	if err != nil {
		return Profile{}, Tokens{}, Unavailable
	}
	if !created {
		return Profile{}, Tokens{}, Failure("AUTH_INVALID_CREDENTIALS")
	}
	return profile, tokens, nil
}

type accessClaims struct {
	jwt.RegisteredClaims
	SessionID string `json:"sid"`
}

func (uc *AuthUseCase) IssueTokens(s Session, refresh string, now time.Time) (Tokens, error) {
	if len(uc.Secret) < 32 {
		return Tokens{}, Unavailable
	}
	claims := accessClaims{SessionID: s.ID, RegisteredClaims: jwt.RegisteredClaims{Subject: s.UserID, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(uc.AccessTTL))}}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(uc.Secret)
	return Tokens{Access: access, Refresh: refresh, AccessSeconds: int(uc.AccessTTL / time.Second), RefreshSeconds: int(s.ExpiresAt.Sub(now) / time.Second)}, err
}

const revokedPrefix = "auth:revoked-session:"

func (uc *AuthUseCase) Authenticate(ctx context.Context, raw string) (Identity, error) {
	if len(uc.Secret) < 32 {
		return Identity{}, Unavailable
	}
	var claims accessClaims
	token, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return uc.Secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !token.Valid || uuid.Validate(claims.Subject) != nil || uuid.Validate(claims.SessionID) != nil {
		return Identity{}, Unauthenticated
	}
	_, revoked, err := uc.Cache.Get(ctx, revokedPrefix+claims.SessionID)
	if err != nil {
		return Identity{}, Unavailable
	}
	if revoked {
		return Identity{}, Unauthenticated
	}
	active, err := uc.Store.ActiveSession(ctx, claims.Subject, claims.SessionID)
	if err != nil {
		return Identity{}, Unavailable
	}
	if !active {
		return Identity{}, Unauthenticated
	}
	profile, err := uc.Store.Profile(ctx, claims.Subject)
	if err != nil {
		return Identity{}, Unavailable
	}
	return Identity{SessionID: claims.SessionID, Profile: profile}, nil
}

func (uc *AuthUseCase) Revoke(ctx context.Context, userID, sid string) error {
	found, err := uc.Store.RevokeSession(ctx, userID, sid)
	if err != nil {
		return Unavailable
	}
	if !found {
		return Failure("NOT_FOUND")
	}
	return uc.Deny(ctx, sid)
}

func (uc *AuthUseCase) Deny(ctx context.Context, sid string) error {
	if err := uc.Cache.Set(ctx, revokedPrefix+sid, []byte("1"), uc.AccessTTL); err != nil {
		return Unavailable
	}
	return nil
}

const InvalidRefresh Failure = "AUTH_INVALID_REFRESH_TOKEN"

func (uc *AuthUseCase) Refresh(ctx context.Context, raw string) (Tokens, error) {
	if raw == "" {
		return Tokens{}, InvalidRefresh
	}
	digest := sha256.Sum256([]byte(raw))
	var issued Tokens
	revoked, err := uc.Store.RotateRefresh(ctx, digest[:], func(s *Session) error {
		now := time.Now().UTC()
		capAt := s.CreatedAt.Add(uc.AbsoluteTTL)
		if !now.Before(s.ExpiresAt) || !now.Before(capAt) {
			return InvalidRefresh
		}
		s.LastUsedAt = now
		s.ExpiresAt = now.Add(uc.RefreshTTL)
		if capAt.Before(s.ExpiresAt) {
			s.ExpiresAt = capAt
		}
		token, next := NewOpaqueToken()
		s.RefreshDigest = next
		var err error
		issued, err = uc.IssueTokens(*s, token, now)
		return err
	})
	if err == InvalidRefresh {
		return Tokens{}, InvalidRefresh
	}
	if err != nil {
		return Tokens{}, Unavailable
	}
	if revoked != "" {
		if err := uc.Deny(ctx, revoked); err != nil {
			return Tokens{}, err
		}
	}
	if issued.Refresh == "" {
		return Tokens{}, InvalidRefresh
	}
	return issued, nil
}

func (uc *AuthUseCase) Sessions(ctx context.Context, userID string) ([]Session, error) {
	sessions, err := uc.Store.Sessions(ctx, userID)
	if err != nil {
		return nil, Unavailable
	}
	return sessions, nil
}

func (uc *AuthUseCase) RevokeOthers(ctx context.Context, current Identity) error {
	ids, err := uc.Store.RevokeOtherSessions(ctx, current.Profile.ID, current.SessionID)
	if err != nil {
		return Unavailable
	}
	for _, id := range ids {
		if err := uc.Deny(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
