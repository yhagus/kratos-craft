package server

import (
	"github.com/go-kratos/kratos/v3/transport/grpc"

	healthv1 "example.com/starter/api/health/v1"
)

func NewGRPCServer(addr string, health healthv1.HealthServiceServer) *grpc.Server {
	srv := grpc.NewServer(grpc.Address(addr))
	healthv1.RegisterHealthServiceServer(srv, health)
	return srv
}
