package biz

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// An access token lives for the configured time, and the refresh token's
// lifetime ends with its session instead of starting over.
func TestIssueTokensLifetimes(t *testing.T) {
	signIn := AuthUsecase{Secret: []byte("0123456789abcdef0123456789abcdef"), AccessTTL: 15 * time.Minute, RefreshTTL: 720 * time.Hour}
	now := time.Date(2030, time.January, 1, 12, 0, 0, 0, time.UTC)
	session := Session{
		ID: "0190a6e0-0000-7000-8000-000000000001", UserID: "0190a6e0-0000-7000-8000-000000000002",
		ExpiresAt: time.Date(2030, time.January, 1, 14, 0, 0, 0, time.UTC),
	}
	tokens, err := signIn.IssueTokens(session, "refresh", now)
	if err != nil {
		t.Fatal(err)
	}
	if tokens.AccessSeconds != 900 {
		t.Errorf("access token lives %d seconds, want 900", tokens.AccessSeconds)
	}
	if tokens.RefreshSeconds != 7200 {
		t.Errorf("refresh token lives %d seconds, want 7200", tokens.RefreshSeconds)
	}

	parts := strings.Split(tokens.Access, ".")
	if len(parts) != 3 {
		t.Fatalf("access token has %d parts, want 3", len(parts))
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Expires int64 `json:"exp"`
	}
	if err := json.Unmarshal(body, &claims); err != nil {
		t.Fatal(err)
	}
	// 2030-01-01T12:15:00Z
	if claims.Expires != 1893500100 {
		t.Errorf("access token expires at %d, want 1893500100", claims.Expires)
	}
}

// Tokens signed with a short secret could be forged, so none are issued.
func TestIssueTokensRefusesShortSecret(t *testing.T) {
	signIn := AuthUsecase{Secret: []byte("only-31-bytes-of-signing-secret"), AccessTTL: time.Minute}
	if tokens, err := signIn.IssueTokens(Session{}, "refresh", time.Now()); !errors.Is(err, Unavailable) || tokens.Access != "" {
		t.Errorf("IssueTokens = %+v, %v, want no access token and %v", tokens, err, Unavailable)
	}
}
