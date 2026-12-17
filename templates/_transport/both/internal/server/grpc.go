package server

import (
	"context"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport/grpc"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authv1 "example.com/starter/api/auth/v1"
	healthv1 "example.com/starter/api/health/v1"
	rolev1 "example.com/starter/api/role/v1"
	"example.com/starter/internal/biz"
	"example.com/starter/internal/service"
)

// NewGRPCServer serves services at addr behind observer and the guard, giving
// each call timeout to finish.
func NewGRPCServer(addr string, timeout time.Duration, services Services, guard Guard, observer Observer) *grpc.Server {
	health, auth, roles := services.Health, services.Auth, services.Roles
	srv := grpc.NewServer(grpc.Address(addr), grpc.Timeout(timeout), grpc.Middleware(observer.rpc, rpcErrors, guard.clientAddress, guard.throttle, authorize(auth.Auth), validate))
	rolev1.RegisterRoleServiceServer(srv, roles)
	rolev1.RegisterPermissionServiceServer(srv, &service.PermissionService{})
	authv1.RegisterAuthServiceServer(srv, auth)
	authv1.RegisterUserServiceServer(srv, services.Users)
	authv1.RegisterSessionServiceServer(srv, &service.SessionService{Auth: auth.Auth})
	healthv1.RegisterHealthServiceServer(srv, health)
	return srv
}

func rpcErrors(next middleware.Handler) middleware.Handler {
	return func(ctx context.Context, req any) (any, error) {
		result, err := next(ctx, req)
		if err == nil {
			return result, nil
		}
		p := respond(ctx, err)
		code := map[int]codes.Code{
			400: codes.InvalidArgument, 401: codes.Unauthenticated, 403: codes.PermissionDenied,
			404: codes.NotFound, 409: codes.FailedPrecondition, 429: codes.ResourceExhausted,
			500: codes.Internal, 503: codes.Unavailable,
		}[p.Status]
		if p.Code == string(biz.EmailTaken) || p.Code == string(biz.RoleNameTaken) {
			code = codes.AlreadyExists
		}
		s := status.New(code, p.Message)
		s, err = s.WithDetails(&errdetails.ErrorInfo{Reason: p.Code})
		if err == nil && len(p.Details) > 0 {
			bad := &errdetails.BadRequest{}
			for _, d := range p.Details {
				bad.FieldViolations = append(bad.FieldViolations, &errdetails.BadRequest_FieldViolation{Field: d.Field, Description: strings.Join(d.Errors, ", ")})
			}
			s, err = s.WithDetails(bad)
		}
		if err != nil {
			return nil, status.Error(codes.Internal, "Internal server error")
		}
		return nil, s.Err()
	}
}
