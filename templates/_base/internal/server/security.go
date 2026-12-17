package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	khttp "github.com/go-kratos/kratos/v3/transport/http"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/service"
)

// Counter counts requests per key in fixed windows.
type Counter interface {
	// Hit records one request and returns the number recorded in key's current window.
	Hit(ctx context.Context, key string, window time.Duration) (int64, error)
}

// Guard holds the browser and abuse controls. Browser controls apply to HTTP
// only; client IP resolution and throttling apply to both transports. The zero
// Guard sets security headers but trusts no origin, skips CSRF checks and does
// not throttle.
type Guard struct {
	Origins    []string // Trusted browser origins for CORS and CSRF.
	CSRF       bool
	HSTS       bool
	TrustProxy bool // Take the client IP from X-Forwarded-For.
	Limits     *conf.Throttle
	Counter    Counter
	// CounterTimeout bounds each counter call so an unreachable Redis leaves
	// most of the request deadline to operations that do not need it.
	CounterTimeout time.Duration
}

// NewGuard builds the controls configured in cfg, counting requests with
// counter. Counter calls get a quarter of the request timeout.
func NewGuard(cfg *conf.Config, counter Counter) Guard {
	return Guard{
		Origins: cfg.CorsOrigins, CSRF: cfg.CsrfEnabled, HSTS: cfg.AppEnv == "production",
		TrustProxy: cfg.TrustProxy, Limits: cfg.Throttle, Counter: counter,
		CounterTimeout: time.Duration(cfg.RequestTimeoutSeconds) * time.Second / 4,
	}
}

// endpointLimits selects the operations whose own limit replaces the global one.
var endpointLimits = map[string]func(*conf.Throttle) *conf.Limit{
	"/api.auth.v1.AuthService/Register":           (*conf.Throttle).GetRegister,
	"/api.auth.v1.AuthService/Login":              (*conf.Throttle).GetLogin,
	"/api.auth.v1.AuthService/ForgotPassword":     (*conf.Throttle).GetMail,
	"/api.auth.v1.AuthService/ResendVerification": (*conf.Throttle).GetMail,
	"/api.auth.v1.AuthService/ResetPassword":      (*conf.Throttle).GetPasswordReset,
}

// Probes stay reachable so orchestrators can observe an overloaded instance.
const healthOperations = "/api.health.v1.HealthService/"

// clientAddress records the caller's IP for throttling and session records.
// Forwarded addresses count only when proxy trust is enabled.
func (g Guard) clientAddress(next middleware.Handler) middleware.Handler {
	return func(ctx context.Context, req any) (any, error) {
		ip := service.RemoteIP(ctx)
		if tr, ok := transport.FromServerContext(ctx); ok && g.TrustProxy {
			first, _, _ := strings.Cut(tr.RequestHeader().Get("x-forwarded-for"), ",")
			if addr, err := netip.ParseAddr(strings.TrimSpace(first)); err == nil {
				ip = addr.Unmap().String()
			}
		}
		return next(service.WithClientIP(ctx, ip), req)
	}
}

// throttle limits requests per client IP. Endpoint limits fail closed when the
// counter is unavailable; the global limit fails open so operations that do not
// need Redis stay available.
func (g Guard) throttle(next middleware.Handler) middleware.Handler {
	return func(ctx context.Context, req any) (any, error) {
		tr, _ := transport.FromServerContext(ctx)
		operation := tr.Operation()
		if g.Counter == nil || strings.HasPrefix(operation, healthOperations) {
			return next(ctx, req)
		}
		bucket, limit, required := "global", g.Limits.GetGlobal(), false
		if endpoint, ok := endpointLimits[operation]; ok {
			bucket, limit, required = operation, endpoint(g.Limits), true
		}
		hitCtx, cancel := context.WithTimeout(ctx, g.CounterTimeout)
		defer cancel()
		hits, err := g.Counter.Hit(hitCtx, "throttle:"+bucket+":"+service.ClientIP(ctx), time.Duration(limit.GetWindowSeconds())*time.Second)
		switch {
		case err != nil && required:
			return nil, biz.Unavailable
		case err != nil:
			slog.WarnContext(ctx, "global throttle unavailable", "error", err)
		case hits > int64(limit.GetCount()):
			return nil, biz.RateLimited
		}
		return next(ctx, req)
	}
}

// filters returns the HTTP browser controls, outermost first.
func (g Guard) filters() []khttp.FilterFunc {
	filters := []khttp.FilterFunc{g.headers, g.cors}
	if g.CSRF {
		filters = append(filters, g.csrf())
	}
	return filters
}

// headers adds the security response headers. Swagger UI needs its own
// scripts and styles, so the documentation pages keep a default policy.
func (g Guard) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("X-Permitted-Cross-Domain-Policies", "none")
		if r.URL.Path != "/docs" && !strings.HasPrefix(r.URL.Path, "/docs/") {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		}
		if g.HSTS {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// cors allows credentialed requests from trusted origins and answers preflight
// requests itself. Untrusted origins get no CORS headers.
func (g Guard) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Add("Vary", "Origin")
		trusted := slices.Contains(g.Origins, origin)
		if trusted {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method != http.MethodOptions || r.Header.Get("Access-Control-Request-Method") == "" {
			next.ServeHTTP(w, r)
			return
		}
		if trusted {
			h.Set("Access-Control-Allow-Methods", "GET, HEAD, PUT, PATCH, POST, DELETE")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600")
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// csrf rejects cross-origin browser mutations from untrusted origins with 403.
// Requests without browser fetch metadata, such as API clients, pass.
func (g Guard) csrf() khttp.FilterFunc {
	protection := http.NewCrossOriginProtection()
	for _, origin := range g.Origins {
		// conf.Load already validated each origin.
		_ = protection.AddTrustedOrigin(origin)
	}
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encodeError(w, r, biz.Forbidden)
	}))
	return protection.Handler
}
