package server

import "github.com/go-kratos/kratos/v3/transport/grpc"

func NewGRPCServer(addr string) *grpc.Server {
	return grpc.NewServer(grpc.Address(addr))
}
