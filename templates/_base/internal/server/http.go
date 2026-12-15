package server

import (
	khttp "github.com/go-kratos/kratos/v3/transport/http"

	healthv1 "example.com/starter/api/health/v1"
)

func NewHTTPServer(addr string, health healthv1.HealthServiceHTTPServer, docsEnabled bool) *khttp.Server {
	srv := khttp.NewServer(khttp.Address(addr))
	healthv1.RegisterHealthServiceHTTPServer(srv, health)
	if docsEnabled {
		registerDocs(srv)
	}
	return srv
}
