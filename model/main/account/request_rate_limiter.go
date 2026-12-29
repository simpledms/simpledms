package account

import (
	"strings"
	"sync"
	"time"
)

const maxRequestRateLimitKeys = 4096

type RequestRateLimiter struct {
	mu       sync.Mutex
	attempts map[string]*requestAttempts
}

func NewRequestRateLimiter() *RequestRateLimiter {
	return &RequestRateLimiter{
		attempts: make(map[string]*requestAttempts),
	}
}

func (qq *RequestRateLimiter) Allow(key string, window time.Duration, limit int) bool {
	_, isAllowed := qq.AllowAt(time.Now(), key, window, limit)
	return isAllowed
}

// Forget starts over for key, so that successful attempts do not count.
func (qq *RequestRateLimiter) Forget(key string) {
	qq.mu.Lock()
	defer qq.mu.Unlock()

	delete(qq.attempts, strings.TrimSpace(key))
}

// AllowAt also returns how long a refused request has to wait.
func (qq *RequestRateLimiter) AllowAt(
	now time.Time,
	key string,
	window time.Duration,
	limit int,
) (time.Duration, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return 0, true
	}
	if limit <= 0 {
		return 0, true
	}

	qq.mu.Lock()
	defer qq.mu.Unlock()

	attempts, exists := qq.attempts[key]
	if !exists {
		qq.makeRoomLocked(now)
		attempts = &requestAttempts{}
		qq.attempts[key] = attempts
	}
	return attempts.allow(now, window, limit)
}

// makeRoomLocked evicts the key that was not used for the longest time if the limiter is full.
// Refusing new keys instead would lock out all visitors who are not in it yet. To lift a limit,
// somebody has to use as many other keys as fit between two attempts. An order that prefers keys at
// their limit is weaker, because those can fill the limiter, and then no other key reaches its limit.
func (qq *RequestRateLimiter) makeRoomLocked(now time.Time) {
	if len(qq.attempts) < maxRequestRateLimitKeys {
		return
	}

	evictedKey := ""
	for key, attempts := range qq.attempts {
		if !attempts.expiresAt.After(now) {
			delete(qq.attempts, key)
			continue
		}
		if evictedKey == "" || attempts.lastUsedAt.Before(qq.attempts[evictedKey].lastUsedAt) {
			evictedKey = key
		}
	}
	if len(qq.attempts) >= maxRequestRateLimitKeys {
		delete(qq.attempts, evictedKey)
	}
}
