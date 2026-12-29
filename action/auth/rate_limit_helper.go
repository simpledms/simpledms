package auth

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

const (
	signInRateLimitWindow         = time.Minute
	signInRateLimitPerIP          = 20
	identityConfirmationRateLimit = 10
	backupCodeRateLimitWindow     = 10 * time.Second
	backupCodeRateLimitPerEmail   = 1
	resetRateLimitWindow          = 10 * time.Minute
	resetRateLimitPerIP           = 10
	resetRateLimitPerEmail        = 3
	passkeyRateLimitWindow        = time.Minute
	passkeyRateLimitPerIP         = 40
)

func clientKeyFromRequest(req *httpx.Request) string {
	return httpx.RateLimitClientKey(req.ClientIP())
}

// limitPasskeyRequests counts each step of signing in or registering a passkey on its own.
func limitPasskeyRequests(
	requestRateLimiter *account.RequestRateLimiter,
	step string,
	req *httpx.Request,
) error {
	if !requestRateLimiter.Allow(
		rateLimitKey(step, clientKeyFromRequest(req)),
		passkeyRateLimitWindow,
		passkeyRateLimitPerIP,
	) {
		return e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many passkey requests. Please try again in a minute.",
		)
	}
	return nil
}

// normalizeEmail must be applied to an address from a form before it is used for the lookup and the
// limit. If the two differed, the limit would tell which addresses have an account.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func rateLimitKey(scope, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	return fmt.Sprintf("%s:%s", strings.TrimSpace(scope), value)
}
