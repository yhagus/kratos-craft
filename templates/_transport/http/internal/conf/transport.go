package conf

// loadTransport returns the listen addresses of an HTTP-only project for
// validation. GRPC_ADDR is not read: no gRPC server is started.
func loadTransport(cfg *Config, _ func(string) string) map[string]string {
	return map[string]string{"HTTP_ADDR": cfg.HttpAddr}
}
