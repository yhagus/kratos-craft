package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"example.com/starter/internal/biz"
)

type problem struct {
	Details []detail `json:"details,omitempty"`
	Status  int      `json:"statusCode"`
	Code    string   `json:"errorCode"`
	Message string   `json:"message"`
}

func describe(err error) problem {
	if errors.Is(err, biz.UnknownRole) {
		err = violations{"roleIds": {"Unknown role"}}
	}
	if errors.Is(err, biz.UnknownPermission) {
		err = violations{"permissions": {"Unknown permission"}}
	}
	var fields violations
	if errors.As(err, &fields) {
		return problem{fields.details(), 400, "VALIDATION_FAILED", fields.Error()}
	}
	var failure biz.Failure
	errors.As(err, &failure)
	// A request that outlives its deadline found the service overloaded, not
	// broken, and the client may retry.
	if failure == "" && errors.Is(err, context.DeadlineExceeded) {
		failure = biz.Unavailable
	}
	p := problem{Code: string(failure)}
	switch failure {
	case badRequest, biz.InvalidToken, biz.InvalidCurrentPassword:
		p.Status, p.Message = 400, "Bad request"
	case biz.Unauthenticated, biz.InvalidCredentials, biz.InvalidRefresh:
		p.Status, p.Message = 401, "Unauthorized"
	case biz.Forbidden, biz.EmailNotVerified:
		p.Status, p.Message = 403, "Forbidden"
	case biz.NotFound:
		p.Status, p.Message = 404, "Not found"
	case biz.EmailTaken, biz.RoleNameTaken, biz.CannotDeleteSelf, biz.RoleProtected:
		p.Status, p.Message = 409, "Conflict"
	case biz.RateLimited:
		p.Status, p.Message = 429, "Too many requests"
	case biz.Unavailable:
		p.Status, p.Message = 503, "Service unavailable"
	default:
		p.Status, p.Code, p.Message = 500, "INTERNAL_ERROR", "Internal server error"
	}
	return p
}

// respond describes err for a response and logs an internal error, the one
// kind whose cause the response hides, so operators can find it by the
// request's correlation fields.
func respond(ctx context.Context, err error) problem {
	p := describe(err)
	if p.Status == http.StatusInternalServerError {
		slog.ErrorContext(ctx, "internal error", "error", err)
	}
	return p
}

func encodeError(w http.ResponseWriter, r *http.Request, err error) {
	p := respond(r.Context(), err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p) // the status is sent; the client went away
}
