package migration_test

import (
	"testing"

	"example.com/starter/internal/server"
)

// rpcEnabled is false in HTTP-only projects: scenarios run every step over
// HTTP and skip gRPC-only checks.
const rpcEnabled = false

// testRPCMissingPolicy has nothing to check: HTTP-only projects start no gRPC
// server.
func testRPCMissingPolicy(*testing.T, server.Services, string) {}
