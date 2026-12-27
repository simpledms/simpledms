package webdav

import (
	"strings"
	"sync"
	"time"

	"github.com/simpledms/simpledms/util/httpx"
)

const (
	webDAVRateLimitWindow      = 5 * time.Minute
	webDAVRateLimitMaxFailures = 10
	// webDAVClientRateLimitMaxFailures is the failure budget of a client address across all
	// usernames. It allows a few misconfigured devices behind a shared address.
	webDAVClientRateLimitMaxFailures = 30
)

type webDAVRateLimiter struct {
	mu          sync.Mutex
	attempts    map[string][]time.Time
	maxKeys     int
	maxFailures int
}

// newWebDAVRateLimiter counts failures per client address and username.
func newWebDAVRateLimiter(maxKeys int) *webDAVRateLimiter {
	return &webDAVRateLimiter{
		attempts:    make(map[string][]time.Time),
		maxKeys:     maxKeys,
		maxFailures: webDAVRateLimitMaxFailures,
	}
}

// newWebDAVClientRateLimiter counts failures per client address; callers pass an empty
// username.
func newWebDAVClientRateLimiter(maxKeys int) *webDAVRateLimiter {
	limiter := newWebDAVRateLimiter(maxKeys)
	limiter.maxFailures = webDAVClientRateLimitMaxFailures
	return limiter
}

// recordFailedAttempt remembers a failed authentication, see retryAfter.
func (qq *webDAVRateLimiter) recordFailedAttempt(remoteAddr string, username string) {
	key := webDAVRateLimitKey(remoteAddr, username)
	if key == "" {
		return
	}

	qq.mu.Lock()
	defer qq.mu.Unlock()

	now := time.Now()
	recentFailures := qq.recentFailuresLocked(key, now)
	// further failures are not needed to keep the key blocked
	if len(recentFailures) < qq.maxFailures {
		recentFailures = append(recentFailures, now)
	}
	qq.attempts[key] = recentFailures
	qq.evictLocked(now)
}

// retryAfter reports how long a client is blocked after too many recent failures, or zero.
func (qq *webDAVRateLimiter) retryAfter(remoteAddr string, username string) time.Duration {
	key := webDAVRateLimitKey(remoteAddr, username)
	if key == "" {
		return 0
	}

	qq.mu.Lock()
	defer qq.mu.Unlock()

	now := time.Now()
	recentFailures := qq.recentFailuresLocked(key, now)
	if len(recentFailures) == 0 {
		delete(qq.attempts, key)
		return 0
	}
	qq.attempts[key] = recentFailures
	if len(recentFailures) < qq.maxFailures {
		return 0
	}
	return recentFailures[0].Add(webDAVRateLimitWindow).Sub(now)
}

func (qq *webDAVRateLimiter) recentFailuresLocked(key string, now time.Time) []time.Time {
	cutoff := now.Add(-webDAVRateLimitWindow)
	history := qq.attempts[key]
	recentFailures := history[:0]
	for _, attemptedAt := range history {
		if attemptedAt.After(cutoff) {
			recentFailures = append(recentFailures, attemptedAt)
		}
	}
	return recentFailures
}

// evictLocked drops expired keys and then the keys with the oldest last failure until at
// most maxKeys remain. The linear scans are fine because the map is bounded by maxKeys
// and they only run once it is full.
func (qq *webDAVRateLimiter) evictLocked(now time.Time) {
	if qq.maxKeys <= 0 || len(qq.attempts) <= qq.maxKeys {
		return
	}

	cutoff := now.Add(-webDAVRateLimitWindow)
	for key, failures := range qq.attempts {
		if len(failures) == 0 || !failures[len(failures)-1].After(cutoff) {
			delete(qq.attempts, key)
		}
	}

	for len(qq.attempts) > qq.maxKeys {
		oldestKey := ""
		var oldestLastFailure time.Time
		for key, failures := range qq.attempts {
			lastFailure := failures[len(failures)-1]
			if oldestKey == "" || lastFailure.Before(oldestLastFailure) {
				oldestKey = key
				oldestLastFailure = lastFailure
			}
		}
		delete(qq.attempts, oldestKey)
	}
}

func webDAVRateLimitKey(remoteAddr string, username string) string {
	host := httpx.RateLimitClientKey(remoteAddr)
	username = strings.ToLower(strings.TrimSpace(username))
	if len(username) > 128 {
		username = username[:128]
	}
	if host == "" && username == "" {
		return ""
	}
	return host + "|" + username
}
