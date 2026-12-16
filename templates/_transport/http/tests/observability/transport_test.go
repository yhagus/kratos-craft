package observability_test

import "testing"

// rpcEnabled is false in HTTP-only projects: scenarios send HTTP traffic only.
const rpcEnabled = false

// liveRPC is unreachable in HTTP-only projects.
func liveRPC(t *testing.T, _, _ string) string {
	t.Helper()
	t.Fatal("gRPC is disabled in HTTP-only projects")
	return ""
}
