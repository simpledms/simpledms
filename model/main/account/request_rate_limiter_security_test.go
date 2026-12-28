package account

import (
	"fmt"
	"testing"
	"time"
)

// Refusing new keys would lock out all visitors who are not in the limiter yet.
func TestRequestRateLimiterAcceptsNewKeysWhenFull(t *testing.T) {
	limiter := NewRequestRateLimiter()
	for i := range maxRequestRateLimitKeys + 100 {
		if !limiter.Allow(fmt.Sprintf("client-%d", i), time.Hour, 1) {
			t.Fatalf("client %d was unexpectedly rejected", i)
		}
	}
	if got := len(limiter.attempts); got != maxRequestRateLimitKeys {
		t.Fatalf("tracked %d keys, want cap %d", got, maxRequestRateLimitKeys)
	}
}

// Whoever is limited could otherwise lift the limit with requests that use other keys, either by
// filling the limiter in advance or by flooding it between two attempts.
func TestRequestRateLimiterKeepsLimitsWhenFlooded(t *testing.T) {
	const limit = 3
	for _, tc := range []struct {
		name        string
		filledKeys  int
		keysBetween int
		window      time.Duration
		limit       int
	}{
		{"filled with keys at their limit", maxRequestRateLimitKeys, 1, time.Hour, 1},
		{"filled with keys below their limit", maxRequestRateLimitKeys, 1, time.Hour, 20},
		{"flooded with keys at their limit", 0, maxRequestRateLimitKeys - 1, time.Hour, 1},
		{"flooded with keys below their limit", 0, maxRequestRateLimitKeys - 1, time.Hour, 20},
		{"flooded with keys that expire earlier", 0, maxRequestRateLimitKeys - 1, time.Minute, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limiter := NewRequestRateLimiter()
			usedKeys := 0
			useOtherKeys := func(count int) {
				for range count {
					usedKeys++
					limiter.Allow(fmt.Sprintf("other-%d", usedKeys), tc.window, tc.limit)
				}
			}
			useOtherKeys(tc.filledKeys)
			for attempt := range limit + 1 {
				isAllowed := limiter.Allow("email", 10*time.Minute, limit)
				if isAllowed != (attempt < limit) {
					t.Fatalf("attempt %d is allowed = %v", attempt+1, isAllowed)
				}
				useOtherKeys(tc.keysBetween)
			}
		})
	}
}

func TestRequestRateLimiterReclaimsExpiredKeys(t *testing.T) {
	limiter := NewRequestRateLimiter()
	if !limiter.Allow("expired", time.Nanosecond, 1) {
		t.Fatal("initial request was rejected")
	}
	for i := 0; i < maxRequestRateLimitKeys-2; i++ {
		if !limiter.Allow(fmt.Sprintf("live-%d", i), time.Hour, 1) {
			t.Fatalf("live key %d was rejected", i)
		}
	}
	if !limiter.Allow("blocked-live", time.Hour, 1) || limiter.Allow("blocked-live", time.Hour, 1) {
		t.Fatal("failed to establish blocked live key")
	}
	time.Sleep(time.Millisecond)
	if !limiter.Allow("replacement", time.Hour, 1) {
		t.Fatal("expired entry prevented a new key")
	}
	if _, exists := limiter.attempts["expired"]; exists {
		t.Fatal("expired key was not reclaimed")
	}
	if limiter.Allow("blocked-live", time.Hour, 1) {
		t.Fatal("reclaiming an expired key evicted a live blocked key")
	}
}
