package service

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v3/errors"

	healthv1 "example.com/starter/api/health/v1"
)

type HealthService struct {
	healthv1.UnimplementedHealthServiceServer
	Database func(context.Context) error
}

func (s *HealthService) Check(ctx context.Context, _ *healthv1.CheckRequest) (*healthv1.CheckResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if s.Database(ctx) != nil {
		return nil, errors.ServiceUnavailable("SERVICE_UNAVAILABLE", "database unavailable")
	}
	return &healthv1.CheckResponse{Status: "ok"}, nil
}
