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
	Credentials(context.Context, string) (User, error)
	Profile(context.Context, string) (Profile, error)
	CreateSession(context.Context, Session) error
	ActiveSession(context.Context, string, string) (bool, error)
	RevokeSession(context.Context, string, string) error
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
	if err := uc.Store.CreateSession(ctx, session); err != nil {
		return Profile{}, Tokens{}, Unavailable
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
	if err := uc.Store.RevokeSession(ctx, userID, sid); err != nil {
		return Unavailable
	}
	return uc.Deny(ctx, sid)
}

func (uc *AuthUseCase) Deny(ctx context.Context, sid string) error {
	if err := uc.Cache.Set(ctx, revokedPrefix+sid, []byte("1"), uc.AccessTTL); err != nil {
		return Unavailable
	}
	return nil
}
