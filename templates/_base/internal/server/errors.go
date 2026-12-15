package server

import (
	"encoding/json"
	"errors"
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
	p := problem{Code: string(failure)}
	switch failure {
	case "BAD_REQUEST", "AUTH_INVALID_TOKEN", "AUTH_INVALID_CURRENT_PASSWORD":
		p.Status, p.Message = 400, "Bad request"
	case "AUTH_UNAUTHENTICATED", "AUTH_INVALID_CREDENTIALS", "AUTH_INVALID_REFRESH_TOKEN":
		p.Status, p.Message = 401, "Unauthorized"
	case "AUTH_FORBIDDEN", "AUTH_EMAIL_NOT_VERIFIED":
		p.Status, p.Message = 403, "Forbidden"
	case "NOT_FOUND":
		p.Status, p.Message = 404, "Not found"
	case "USER_EMAIL_TAKEN", "ROLE_NAME_TAKEN", "USER_CANNOT_DELETE_SELF", "ROLE_PROTECTED", "CONFLICT":
		p.Status, p.Message = 409, "Conflict"
	case "RATE_LIMITED":
		p.Status, p.Message = 429, "Too many requests"
	case biz.Unavailable:
		p.Status, p.Message = 503, "Service unavailable"
	default:
		p.Status, p.Code, p.Message = 500, "INTERNAL_ERROR", "Internal server error"
	}
	return p
}

func encodeError(w http.ResponseWriter, _ *http.Request, err error) {
	p := describe(err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p) // the status is sent; the client went away
}
