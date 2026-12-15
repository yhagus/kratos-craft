package server

import (
	"context"
	"slices"
	"strings"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	policy "example.com/starter/api/policy/v1"
	"example.com/starter/internal/biz"
	"example.com/starter/internal/service"
)

func operationPolicy(operation string) *policy.Access {
	name := strings.ReplaceAll(strings.TrimPrefix(operation, "/"), "/", ".")
	desc, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
	if err != nil {
		return nil
	}
	access, _ := proto.GetExtension(desc.Options(), policy.E_Access).(*policy.Access)
	return access
}

func authorize(auth *biz.AuthUseCase) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			tr, _ := transport.FromServerContext(ctx)
			access := operationPolicy(tr.Operation())
			if access.GetPublic() {
				return next(ctx, req)
			}
			scheme, raw, ok := strings.Cut(tr.RequestHeader().Get("authorization"), " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") || raw == "" {
				return nil, biz.Unauthenticated
			}
			id, err := auth.Authenticate(ctx, raw)
			if err != nil {
				return nil, err
			}
			ctx = service.WithIdentity(ctx, id)
			if !access.GetAuthenticated() && (access.GetPermission() == "" || !slices.Contains(id.Profile.Permissions, access.GetPermission())) {
				err := biz.Failure("AUTH_FORBIDDEN")
				auth.Audit.Result(ctx, biz.AuditEvent{Action: biz.AuditAccessDenied, Details: map[string]any{"operation": tr.Operation()}}, err)
				return nil, err
			}
			return next(ctx, req)
		}
	}
}
