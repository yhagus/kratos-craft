package server

import (
	"github.com/go-kratos/kratos/v3/transport"

	"example.com/starter/internal/conf"
)

// NewTransports returns the API servers of a dual-transport project: HTTP and
// gRPC, serving the same services behind the same guard and observer.
func NewTransports(cfg *conf.Config, services Services, guard Guard, observer Observer) []transport.Server {
	return []transport.Server{
		NewHTTPServer(cfg.HttpAddr, services, cfg.DocsEnabled, guard, observer),
		NewGRPCServer(cfg.GrpcAddr, services, guard, observer),
	}
}
