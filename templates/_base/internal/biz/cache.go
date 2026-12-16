package biz

import (
	"context"
	"time"
)

// Cache is opt-in. Get reports a miss as (nil, false, nil).
type Cache interface {
	Get(context.Context, string) ([]byte, bool, error)
	Set(context.Context, string, []byte, time.Duration) error
	Delete(context.Context, string) error
	Expire(context.Context, string, time.Duration) error
}
