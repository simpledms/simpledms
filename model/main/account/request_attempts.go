package account

import (
	"slices"
	"time"
)

// requestAttempts are the requests that a RequestRateLimiter allowed for one key.
type requestAttempts struct {
	allowedAt  []time.Time
	lastUsedAt time.Time
	expiresAt  time.Time
}

// allow returns how long a refused request has to wait.
func (qq *requestAttempts) allow(
	now time.Time,
	window time.Duration,
	limit int,
) (time.Duration, bool) {
	qq.lastUsedAt = now
	cutoff := now.Add(-window)
	qq.allowedAt = slices.DeleteFunc(qq.allowedAt, func(allowedAt time.Time) bool {
		return !allowedAt.After(cutoff)
	})
	if len(qq.allowedAt) >= limit {
		return qq.allowedAt[0].Add(window).Sub(now), false
	}

	qq.allowedAt = append(qq.allowedAt, now)
	qq.expiresAt = now.Add(window)
	return 0, true
}
