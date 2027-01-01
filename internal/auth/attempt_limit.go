package auth

import (
	"context"
	"time"

	"github.com/emberr-app/emberr-server/internal/store"
)

func countOrRefuse(ctx context.Context, rateLimits store.RateLimitTable, limitKey string, limit int, window time.Duration, now time.Time) error {
	allowed, err := rateLimits.CountAttempt(ctx, limitKey, limit, window, now)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrTooManyAttempts
	}
	return nil
}
