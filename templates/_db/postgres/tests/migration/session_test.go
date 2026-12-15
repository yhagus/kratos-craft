package migration_test

import (
	"encoding/json"
	"testing"
	"time"

	v1 "example.com/starter/api/auth/v1"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
)

func testDeviceList(t *testing.T, base, access, sid string) {
	b, _ := authHTTP(t, base, "GET", "sessions", "", access, 200, "")
	var devices []struct {
		ID, UserAgent, IP string
		Current           bool
	}
	if json.Unmarshal(b, &devices) != nil || len(devices) != 2 || !devices[1].Current || devices[1].ID != sid || devices[0].Current || devices[1].IP == "" || devices[1].UserAgent == "" {
		t.Fatal("expected latest login first, earlier HTTP device current with metadata")
	}
}

func testRotation(t *testing.T, base string, rpc v1.AuthServiceClient) {
	_, cookies := authHTTP(t, base, "POST", "login", `{"email":"admin@example.test","password":"test-admin-secret"}`, "", 200, "")
	b, replacement := authHTTP(t, base, "POST", "refresh", "", "", 200, "", cookies...)
	var pair v1.TokenPair
	if protojson.Unmarshal(b, &pair) != nil || pair.RefreshToken == cookies[0].Value || pair.AccessToken == "" || pair.TokenType != "Bearer" || pair.ExpiresIn != 900 || len(replacement) != 1 || replacement[0].Value != pair.RefreshToken || replacement[0].MaxAge != 2592000 {
		t.Fatal("cookie rotation failed")
	}
	type result struct {
		pair *v1.TokenPair
		code codes.Code
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			next, code := tryRefresh(t.Context(), base, rpc, pair.RefreshToken)
			results <- result{next, code}
		}()
	}
	close(start)
	a, bad := <-results, <-results
	if a.code != codes.OK {
		a, bad = bad, a
	}
	if a.code != codes.OK || bad.code != codes.Unauthenticated || a.pair.RefreshToken == pair.RefreshToken {
		t.Fatalf("expected one winner, one rejection: %v / %v", a.code, bad.code)
	}
	authHTTP(t, base, "GET", "me", "", a.pair.AccessToken, 401, "AUTH_UNAUTHENTICATED")
	authHTTP(t, base, "POST", "refresh", `{"refreshToken":"`+a.pair.RefreshToken+`"}`, "", 401, "AUTH_INVALID_REFRESH_TOKEN")
}

func testRevocation(t *testing.T, base string, auth v1.AuthServiceClient, devices v1.SessionServiceClient, access string) {
	ctx := t.Context()
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fixture := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	fixture("UPDATE users SET email_verified=true WHERE email='other@example.test'")
	login := func(email string) *v1.LoginResponse {
		t.Helper()
		return signIn(t, base, auth, email, "test-admin-secret")
	}
	list := func(token string) []*v1.SessionView {
		t.Helper()
		resp := &v1.ListMySessionsResponse{}
		var err error
		if rpcEnabled {
			resp, err = devices.ListMySessions(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token), &v1.ListMySessionsRequest{})
		} else {
			b, _ := authHTTP(t, base, "GET", "sessions", "", token, 200, "")
			err = protojson.Unmarshal([]byte(`{"items":`+string(b)+`}`), resp)
		}
		if err != nil || len(resp.Items) == 0 {
			t.Fatalf("list sessions: %v", err)
		}
		return resp.Items
	}
	other := login("other@example.test")
	foreign := list(other.AccessToken)[0].Id
	authHTTP(t, base, "DELETE", "sessions/"+foreign, "", access, 404, "NOT_FOUND")
	first := login("admin@example.test")
	id := list(first.AccessToken)[0].Id
	authHTTP(t, base, "DELETE", "sessions/"+id, "", access, 204, "")
	if _, code := tryRefresh(ctx, base, auth, first.RefreshToken); code != codes.Unauthenticated {
		t.Fatal("revoked token accepted")
	}
	second := login("admin@example.test")
	bearer := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+access)
	if !rpcEnabled {
		authHTTP(t, base, "DELETE", "sessions", "", access, 204, "")
	} else if _, err := devices.RevokeOtherSessions(bearer, &v1.RevokeOtherSessionsRequest{}); err != nil {
		t.Fatal(err)
	}
	authHTTP(t, base, "GET", "me", "", second.AccessToken, 401, "AUTH_UNAUTHENTICATED")
	if remaining := list(access); len(remaining) != 1 || !remaining[0].Current {
		t.Fatal("unexpected surviving logins")
	}
	// Age the other account's session without waiting for the 90-day deadline.
	fixture("UPDATE sessions SET created_at=now()-interval '89 days' WHERE id=$1", foreign)
	b, _ := authHTTP(t, base, "POST", "refresh", `{"refreshToken":"`+other.RefreshToken+`"}`, "", 200, "")
	var pair v1.TokenPair
	if protojson.Unmarshal(b, &pair) != nil {
		t.Fatal("failed to refresh foreign session")
	}
	aged := list(pair.AccessToken)[0]
	if aged.ExpiresAt.AsTime().Sub(aged.CreatedAt.AsTime()) != 90*24*time.Hour || !aged.LastUsedAt.AsTime().After(aged.CreatedAt.AsTime()) {
		t.Fatal("absolute cap ignored")
	}
	fixture("UPDATE sessions SET expires_at=now()-interval '1 second' WHERE id=$1", foreign)
	authHTTP(t, base, "POST", "refresh", `{"refreshToken":"`+pair.RefreshToken+`"}`, "", 401, "AUTH_INVALID_REFRESH_TOKEN")
	authHTTP(t, base, "GET", "me", "", pair.AccessToken, 401, "AUTH_UNAUTHENTICATED")
}
