package conf

// loadTransport reads the gRPC address and returns the listen addresses of a
// dual-transport project for validation.
func loadTransport(cfg *Config, lookup func(string) string) map[string]string {
	cfg.GrpcAddr = lookup("GRPC_ADDR")
	return map[string]string{"HTTP_ADDR": cfg.HttpAddr, "GRPC_ADDR": cfg.GrpcAddr}
}
