package server

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/telemetry"
)

// Operation labels for HTTP requests that reach no Protobuf operation: no
// route matched, or a plain handler such as /docs served them.
const (
	unmatchedOperation = "unmatched"
	otherOperation     = "other"
)

// requestIDHeader carries the request ID in both directions.
const requestIDHeader = "X-Request-ID"

// Observer gives every API request a request ID, a server span and an access
// log line, records its metrics and serves the restricted /metrics endpoint.
// The zero Observer correlates and traces requests, records no metrics and
// serves no /metrics.
type Observer struct {
	Metrics       *telemetry.Metrics
	ExposeMetrics bool
	// A scrape is allowed with Token as a bearer token, or without a token
	// from a direct (unproxied) client inside Networks.
	Token    string
	Networks []netip.Prefix
}

// NewObserver builds the observer configured in cfg, recording into metrics.
func NewObserver(cfg *conf.Config, metrics *telemetry.Metrics) Observer {
	o := Observer{Metrics: metrics, ExposeMetrics: cfg.MetricsEnabled, Token: cfg.MetricsToken}
	for _, network := range cfg.MetricsAllowedNetworks {
		o.Networks = append(o.Networks, netip.MustParsePrefix(network)) // Validated by conf.Load.
	}
	return o
}

// requestInfo lets the HTTP middleware report the matched operation back to
// the outer filter.
type requestInfo struct{ operation string }

type requestInfoKey struct{}

// http observes HTTP requests. It runs outermost, so requests that the
// browser controls reject or no route matches are observed too.
func (o Observer) http(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		id := telemetry.AcceptRequestID(r.Header.Get(requestIDHeader))
		w.Header().Set(requestIDHeader, id)
		info := &requestInfo{}
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx = telemetry.WithRequestID(context.WithValue(ctx, requestInfoKey{}, info), id)
		ctx, span := telemetry.Tracer().Start(ctx, "HTTP "+r.Method, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("http.request.method", r.Method), attribute.String("url.path", r.URL.Path),
				attribute.String("request.id", id)))
		defer span.End()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r.WithContext(ctx))

		operation := info.operation
		switch {
		case operation != "":
			span.SetName(operation)
		case rec.status == http.StatusNotFound || rec.status == http.StatusMethodNotAllowed:
			operation = unmatchedOperation
		default:
			operation = otherOperation
		}
		span.SetAttributes(attribute.Int("http.response.status_code", rec.status))
		outcome := telemetry.OutcomeSuccess
		switch {
		case rec.status >= 500:
			outcome = telemetry.OutcomeServerError
			span.SetStatus(otelcodes.Error, http.StatusText(rec.status))
		case rec.status >= 400:
			outcome = telemetry.OutcomeClientError
		}
		elapsed := time.Since(started)
		o.Metrics.RecordRequest("http", operation, strconv.Itoa(rec.status), outcome, elapsed)
		slog.Log(ctx, accessLevel(operation, outcome), "request", "transport", "http", "operation", operation,
			"method", r.Method, "path", r.URL.Path, "status", rec.status, "duration", elapsed)
	})
}

// operation reports the Protobuf operation of an HTTP request to o.http.
func (o Observer) operation(next middleware.Handler) middleware.Handler {
	return func(ctx context.Context, req any) (any, error) {
		info, ok := ctx.Value(requestInfoKey{}).(*requestInfo)
		if tr, found := transport.FromServerContext(ctx); ok && found {
			info.operation = tr.Operation()
		}
		return next(ctx, req)
	}
}

// rpc observes gRPC requests. It runs outermost, so it sees the status that
// rpcErrors maps each error to.
func (o Observer) rpc(next middleware.Handler) middleware.Handler {
	return func(ctx context.Context, req any) (any, error) {
		started := time.Now()
		tr, _ := transport.FromServerContext(ctx)
		operation := tr.Operation()
		id := telemetry.AcceptRequestID(tr.RequestHeader().Get(requestIDHeader))
		tr.ReplyHeader().Set(requestIDHeader, id)
		ctx = otel.GetTextMapPropagator().Extract(ctx, tr.RequestHeader())
		ctx = telemetry.WithRequestID(ctx, id)
		ctx, span := telemetry.Tracer().Start(ctx, operation, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("rpc.system", "grpc"), attribute.String("rpc.method", operation),
				attribute.String("request.id", id)))
		defer span.End()
		reply, err := next(ctx, req)

		code := status.Code(err)
		span.SetAttributes(attribute.Int("rpc.grpc.status_code", int(code)))
		outcome := rpcOutcome(code)
		if outcome == telemetry.OutcomeServerError {
			span.SetStatus(otelcodes.Error, code.String())
		}
		elapsed := time.Since(started)
		o.Metrics.RecordRequest("grpc", operation, code.String(), outcome, elapsed)
		slog.Log(ctx, accessLevel(operation, outcome), "request", "transport", "grpc", "operation", operation,
			"status", code.String(), "duration", elapsed)
		return reply, err
	}
}

// rpcOutcome classifies a gRPC status like the HTTP status it maps from.
func rpcOutcome(code codes.Code) string {
	switch code {
	case codes.OK:
		return telemetry.OutcomeSuccess
	case codes.Unknown, codes.DeadlineExceeded, codes.Unimplemented, codes.Internal, codes.Unavailable, codes.DataLoss:
		return telemetry.OutcomeServerError
	default:
		return telemetry.OutcomeClientError
	}
}

// accessLevel keeps frequent probe requests out of info logs.
func accessLevel(operation, outcome string) slog.Level {
	switch {
	case outcome == telemetry.OutcomeServerError:
		return slog.LevelWarn
	case strings.HasPrefix(operation, healthOperations):
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// metrics serves the Prometheus metrics to allowed scrapers.
func (o Observer) metrics() http.Handler {
	metrics := o.Metrics.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !o.scrapeAllowed(r) {
			encodeError(w, r, biz.Failure("AUTH_FORBIDDEN"))
			return
		}
		metrics.ServeHTTP(w, r)
	})
}

// scrapeAllowed accepts the bearer token, or a client inside Networks. A
// forwarded request may come from anywhere behind a local proxy, so only the
// token admits it.
func (o Observer) scrapeAllowed(r *http.Request) bool {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && o.Token != "" {
		return subtle.ConstantTimeCompare([]byte(token), []byte(o.Token)) == 1
	}
	for _, header := range []string{"X-Forwarded-For", "Forwarded", "X-Real-IP"} {
		if r.Header.Get(header) != "" {
			return false
		}
	}
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	for _, network := range o.Networks {
		if network.Contains(remote.Addr().Unmap()) {
			return true
		}
	}
	return false
}

// statusRecorder captures the status code written through it.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
