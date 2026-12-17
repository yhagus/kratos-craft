package migration_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	grpcHealth "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"example.com/starter/internal/server"
)

// rpcEnabled is true in dual-transport projects: scenarios also check each
// operation's gRPC equivalent and log in, refresh and list sessions over gRPC.
const rpcEnabled = true

// testRPCMissingPolicy checks that the gRPC server denies an operation that
// declares no policy, as the HTTP server does.
func testRPCMissingPolicy(t *testing.T, services server.Services, token string) {
	t.Helper()
	g := server.NewGRPCServer("127.0.0.1:0", 10*time.Second, services, server.Guard{}, server.Observer{})
	endpoint, err := g.Endpoint()
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = g.Start(t.Context()) }() // Start returns once the server stops
	defer func() {
		if err := g.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	conn, err := grpc.NewClient(endpoint.Host, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := grpcHealth.NewHealthClient(conn)
	if _, err := client.Check(t.Context(), &grpcHealth.HealthCheckRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("undeclared: %v", err)
	}
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	if _, err := client.Check(ctx, &grpcHealth.HealthCheckRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("undeclared: %v", err)
	}
}
