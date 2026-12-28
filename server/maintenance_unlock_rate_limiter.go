package server

import (
	"net/http"
	"net/netip"
	"time"

	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/util/httpx"
)

const (
	maintenanceUnlockAttemptLimit  = 5
	maintenanceUnlockAttemptWindow = time.Minute
)

type maintenanceUnlockRateLimiter struct {
	rateLimiter    *account.RequestRateLimiter
	trustedProxies []netip.Prefix
}

func newMaintenanceUnlockRateLimiter(
	trustedProxies []netip.Prefix,
) *maintenanceUnlockRateLimiter {
	return &maintenanceUnlockRateLimiter{
		rateLimiter:    account.NewRequestRateLimiter(),
		trustedProxies: append([]netip.Prefix(nil), trustedProxies...),
	}
}

func (qq *maintenanceUnlockRateLimiter) allow(
	req *http.Request,
	now time.Time,
) (int, bool) {
	retryAfter, isAllowed := qq.rateLimiter.AllowAt(
		now,
		qq.clientKey(req),
		maintenanceUnlockAttemptWindow,
		maintenanceUnlockAttemptLimit,
	)
	if isAllowed {
		return 0, true
	}
	return retryAfterSeconds(retryAfter), false
}

func (qq *maintenanceUnlockRateLimiter) clientKey(req *http.Request) string {
	clientIP, ok := httpx.ClientIPThroughTrustedProxies(req, qq.trustedProxies)
	if !ok {
		return "unknown"
	}
	return httpx.RateLimitClientKey(clientIP.String())
}

func retryAfterSeconds(retryAfter time.Duration) int {
	seconds := int((retryAfter + time.Second - 1) / time.Second)
	if seconds < 1 {
		return 1
	}
	return seconds
}
