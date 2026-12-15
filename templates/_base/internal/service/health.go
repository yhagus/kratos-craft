package service

import (
	"context"
	"time"

	healthv1 "example.com/starter/api/health/v1"
	"example.com/starter/internal/biz"
)

type HealthService struct {
	healthv1.UnimplementedHealthServiceServer
	Redis    func(context.Context) error
	Database func(context.Context) error
}

func (s *HealthService) Check(ctx context.Context, _ *healthv1.CheckRequest) (*healthv1.CheckResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if s.Database(ctx) != nil || s.Redis(ctx) != nil {
		return nil, biz.Unavailable
	}
	return &healthv1.CheckResponse{Status: "ok"}, nil
}

func (*HealthService) Live(context.Context, *healthv1.LiveRequest) (*healthv1.LiveResponse, error) {
	return &healthv1.LiveResponse{Status: "ok"}, nil
}
