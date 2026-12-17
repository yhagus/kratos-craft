package server

import (
	"time"

	"github.com/go-kratos/kratos/v3/transport"

	"example.com/starter/internal/conf"
)

// NewTransports returns the API servers of a dual-transport project: HTTP and
// gRPC, serving the same services behind the same guard and observer.
func NewTransports(cfg *conf.Config, services Services, guard Guard, observer Observer) []transport.Server {
	timeout := time.Duration(cfg.RequestTimeoutSeconds) * time.Second
	return []transport.Server{
		NewHTTPServer(cfg.HttpAddr, timeout, services, cfg.DocsEnabled, guard, observer),
		NewGRPCServer(cfg.GrpcAddr, timeout, services, guard, observer),
	}
}
