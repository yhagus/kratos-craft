package observability_test

import (
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	healthv1 "example.com/starter/api/health/v1"
)

// rpcEnabled is true in dual-transport projects: scenarios also send gRPC
// traffic.
const rpcEnabled = true

// liveRPC calls the gRPC liveness probe with requestID and returns the
// x-request-id the server replied with.
func liveRPC(t *testing.T, addr, requestID string) string {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var header metadata.MD
	ctx := metadata.AppendToOutgoingContext(t.Context(), "x-request-id", requestID)
	if _, err := healthv1.NewHealthServiceClient(conn).Live(ctx, &healthv1.LiveRequest{}, grpc.Header(&header)); err != nil {
		t.Fatal(err)
	}
	if values := header.Get("x-request-id"); len(values) > 0 {
		return values[0]
	}
	return ""
}
