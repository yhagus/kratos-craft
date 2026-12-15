package server

import "github.com/go-kratos/kratos/v3/transport/grpc"

func NewGRPCServer(addr string) *grpc.Server {
	if addr == "" {
		addr = ":9000"
	}
	return grpc.NewServer(grpc.Address(addr))
}
