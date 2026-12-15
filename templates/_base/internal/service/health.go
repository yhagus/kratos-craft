package service

import (
	"context"

	healthv1 "example.com/starter/api/health/v1"
)

type HealthService struct {
	healthv1.UnimplementedHealthServiceServer
}

func (*HealthService) Check(context.Context, *healthv1.CheckRequest) (*healthv1.CheckResponse, error) {
	return &healthv1.CheckResponse{Status: "ok"}, nil
}
