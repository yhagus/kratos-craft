package server

import (
	"encoding/json"
	"net/http"
	"time"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	authv1 "example.com/starter/api/auth/v1"
	healthv1 "example.com/starter/api/health/v1"
	rolev1 "example.com/starter/api/role/v1"
	"example.com/starter/internal/biz"
	"example.com/starter/internal/service"
)

// NewHTTPServer serves services at addr, giving each request timeout to
// finish. observer runs outermost, then the guard's browser controls.
func NewHTTPServer(addr string, timeout time.Duration, services Services, docsEnabled bool, guard Guard, observer Observer) *khttp.Server {
	health, auth, roles := services.Health, services.Auth, services.Roles
	missing := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { encodeError(w, r, biz.NotFound) })
	srv := khttp.NewServer(
		khttp.Address(addr), khttp.Timeout(timeout), khttp.Filter(append([]khttp.FilterFunc{observer.http}, guard.filters()...)...), khttp.Middleware(observer.operation, guard.clientAddress, guard.throttle, authorize(auth.Auth), validate), khttp.ErrorEncoder(encodeError), khttp.ResponseEncoder(encodeResponse),
		khttp.RequestDecoder(decodeBody), khttp.RequestVarsDecoder(decodeVars), khttp.RequestQueryDecoder(decodeQuery),
		khttp.NotFoundHandler(missing), khttp.MethodNotAllowedHandler(missing),
	)
	rolev1.RegisterRoleServiceHTTPServer(srv, roles)
	rolev1.RegisterPermissionServiceHTTPServer(srv, &service.PermissionService{})
	authv1.RegisterAuthServiceHTTPServer(srv, auth)
	authv1.RegisterUserServiceHTTPServer(srv, services.Users)
	authv1.RegisterSessionServiceHTTPServer(srv, &service.SessionService{Auth: auth.Auth})
	healthv1.RegisterHealthServiceHTTPServer(srv, health)
	if docsEnabled {
		registerDocs(srv)
	}
	if observer.ExposeMetrics {
		srv.Handle("/metrics", observer.metrics())
	}
	return srv
}

func encodeResponse(w http.ResponseWriter, r *http.Request, value any) error {
	switch value.(type) {
	case *authv1.DeleteUserResponse, *authv1.RevokeUserSessionResponse, *rolev1.DeleteRoleResponse, *authv1.LogoutResponse, *authv1.RevokeOtherSessionsResponse, *authv1.RevokeMySessionResponse, *authv1.VerifyEmailResponse, *authv1.ResetPasswordResponse, *authv1.ChangePasswordResponse:
		w.WriteHeader(http.StatusNoContent)
		_, err := w.Write(nil)
		return err
	case *authv1.ResendVerificationResponse, *authv1.ForgotPasswordResponse:
		w.WriteHeader(http.StatusAccepted)
		_, err := w.Write(nil)
		return err
	}
	msg := value.(proto.Message)
	data, err := (protojson.MarshalOptions{EmitUnpopulated: true}).Marshal(msg)
	if err != nil {
		return err
	}
	// Only non-paginated list responses use bare arrays.
	fields := msg.ProtoReflect().Descriptor().Fields()
	if fields.Len() == 1 && fields.Get(0).Name() == "items" && fields.Get(0).IsList() {
		var wrapper struct{ Items json.RawMessage }
		if err := json.Unmarshal(data, &wrapper); err != nil {
			return err
		}
		data = wrapper.Items
	}
	w.Header().Set("Content-Type", "application/json")
	switch value.(type) {
	case *rolev1.RoleView, *authv1.UserView:
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
	}
	_, err = w.Write(data)
	return err
}
