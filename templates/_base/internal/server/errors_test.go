package server

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestDescribeExpiredDeadline(t *testing.T) {
	for _, err := range []error{context.DeadlineExceeded, fmt.Errorf("lock user: %w", context.DeadlineExceeded)} {
		p := describe(err)
		if p.Status != 503 || p.Code != "SERVICE_UNAVAILABLE" || p.Message != "Service unavailable" {
			t.Errorf("describe(%v) = %+v, want 503 SERVICE_UNAVAILABLE", err, p)
		}
	}
	if p := describe(errors.New("boom")); p.Status != 500 || p.Code != "INTERNAL_ERROR" {
		t.Errorf("describe(boom) = %+v, want 500 INTERNAL_ERROR", p)
	}
}
