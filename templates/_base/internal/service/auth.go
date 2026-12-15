package service

import (
	"context"
	"net"
	"net/http"

	"github.com/go-kratos/kratos/v3/transport"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"google.golang.org/grpc/peer"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "example.com/starter/api/auth/v1"
	"example.com/starter/internal/biz"
)

type AuthService struct {
	v1.UnimplementedAuthServiceServer
	// Users serves profile updates through the user operations.
	Users         *UserService
	Accounts      biz.AccountUsecase
	Auth          *biz.AuthUsecase
	SecureCookies bool
}

func UserView(p biz.Profile) *v1.UserView {
	out := &v1.UserView{Id: p.ID, Name: p.Name, Email: p.Email, EmailVerified: p.EmailVerified, CreatedAt: timestamppb.New(p.CreatedAt), UpdatedAt: timestamppb.New(p.UpdatedAt), Permissions: p.Permissions}
	for _, r := range p.Roles {
		out.Roles = append(out.Roles, &v1.UserView_Role{Id: r.ID, Name: r.Name})
	}
	return out
}

type clientIPKey struct{}

// WithClientIP records the client IP the transport layer resolved for the request.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

// ClientIP returns the IP recorded by WithClientIP, or the connected peer's IP.
func ClientIP(ctx context.Context) string {
	if ip, ok := ctx.Value(clientIPKey{}).(string); ok {
		return ip
	}
	return RemoteIP(ctx)
}

// RemoteIP returns the IP of the connected peer, ignoring forwarding headers.
func RemoteIP(ctx context.Context) string {
	var addr string
	if r, ok := khttp.RequestFromServerContext(ctx); ok {
		addr = r.RemoteAddr
	} else if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		addr = p.Addr.String()
	}
	ip, _, _ := net.SplitHostPort(addr)
	return ip
}

func (s *AuthService) refreshCookie(ctx context.Context, value string, seconds int) {
	khttp.SetCookie(ctx, &http.Cookie{Name: "refresh_token", Value: value, Path: "/api/v1/auth", HttpOnly: true, Secure: s.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: seconds})
}

func (s *AuthService) Register(ctx context.Context, in *v1.RegisterRequest) (*v1.UserView, error) {
	p, err := s.Accounts.Register(ctx, in.Email, in.Password, in.Name)
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}

func (s *AuthService) VerifyEmail(ctx context.Context, in *v1.VerifyEmailRequest) (*v1.VerifyEmailResponse, error) {
	if err := s.Accounts.VerifyEmail(ctx, in.Token); err != nil {
		return nil, err
	}
	return &v1.VerifyEmailResponse{}, nil
}

func (s *AuthService) ResendVerification(ctx context.Context, in *v1.ResendVerificationRequest) (*v1.ResendVerificationResponse, error) {
	if err := s.Accounts.ResendVerification(ctx, in.Email); err != nil {
		return nil, err
	}
	return &v1.ResendVerificationResponse{}, nil
}

func (s *AuthService) ForgotPassword(ctx context.Context, in *v1.ForgotPasswordRequest) (*v1.ForgotPasswordResponse, error) {
	if err := s.Accounts.ForgotPassword(ctx, in.Email); err != nil {
		return nil, err
	}
	return &v1.ForgotPasswordResponse{}, nil
}

func (s *AuthService) ResetPassword(ctx context.Context, in *v1.ResetPasswordRequest) (*v1.ResetPasswordResponse, error) {
	if err := s.Accounts.ResetPassword(ctx, in.Token, in.Password); err != nil {
		return nil, err
	}
	return &v1.ResetPasswordResponse{}, nil
}

func (s *AuthService) ChangePassword(ctx context.Context, in *v1.ChangePasswordRequest) (*v1.ChangePasswordResponse, error) {
	if err := s.Accounts.ChangePassword(ctx, Current(ctx), in.CurrentPassword, in.NewPassword); err != nil {
		return nil, err
	}
	return &v1.ChangePasswordResponse{}, nil
}

func (s *AuthService) Login(ctx context.Context, in *v1.LoginRequest) (*v1.LoginResponse, error) {
	tr, _ := transport.FromServerContext(ctx)
	profile, tokens, err := s.Auth.Login(ctx, in.Email, in.Password, tr.RequestHeader().Get("user-agent"), ClientIP(ctx))
	if err != nil {
		return nil, err
	}
	s.refreshCookie(ctx, tokens.Refresh, tokens.RefreshSeconds)
	return &v1.LoginResponse{User: UserView(profile), AccessToken: tokens.Access, RefreshToken: tokens.Refresh, ExpiresIn: int32(tokens.AccessSeconds), TokenType: "Bearer"}, nil
}

type identityKey struct{}

func WithIdentity(ctx context.Context, id biz.Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}
func Current(ctx context.Context) biz.Identity {
	return ctx.Value(identityKey{}).(biz.Identity)
}

func (s *AuthService) GetProfile(ctx context.Context, _ *v1.GetProfileRequest) (*v1.UserView, error) {
	return UserView(Current(ctx).Profile), nil
}

func (s *AuthService) Logout(ctx context.Context, _ *v1.LogoutRequest) (*v1.LogoutResponse, error) {
	current := Current(ctx)
	if err := s.Auth.Revoke(ctx, current.Profile.ID, current.SessionID); err != nil {
		return nil, err
	}
	s.refreshCookie(ctx, "", -1)
	return &v1.LogoutResponse{}, nil
}

func (s *AuthService) Refresh(ctx context.Context, in *v1.RefreshRequest) (*v1.TokenPair, error) {
	raw := in.GetRefreshToken()
	if r, ok := khttp.RequestFromServerContext(ctx); ok && in.RefreshToken == nil {
		if c, err := r.Cookie("refresh_token"); err == nil {
			raw = c.Value
		}
	}
	tokens, err := s.Auth.Refresh(ctx, raw)
	if err != nil {
		return nil, err
	}
	s.refreshCookie(ctx, tokens.Refresh, tokens.RefreshSeconds)
	return &v1.TokenPair{AccessToken: tokens.Access, RefreshToken: tokens.Refresh, ExpiresIn: int32(tokens.AccessSeconds), TokenType: "Bearer"}, nil
}
