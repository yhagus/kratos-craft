package server

import (
	"github.com/go-kratos/kratos/v3/transport"

	"example.com/starter/internal/conf"
)

// NewTransports returns the API servers of an HTTP-only project. The
// Protobuf services keep their gRPC bindings, but no gRPC server is started.
func NewTransports(cfg *conf.Config, services Services, guard Guard, observer Observer) []transport.Server {
	return []transport.Server{NewHTTPServer(cfg.HttpAddr, services, cfg.DocsEnabled, guard, observer)}
}
