package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/simpledms/simpledms/util/accountutil"
)

// webDAVClientFailureBudget mirrors the per-client failure budget of the WebDAV handler.
const webDAVClientFailureBudget = 30

// Every Basic auth attempt costs a PBKDF2 hash. A client that used up its failure budget
// must not make the server hash again for unknown usernames, or rotating usernames would
// exhaust the CPU. A valid credential behind the same address still works, so that one
// misconfigured device does not lock out the others behind a shared address.
func TestWebDAVClientOverFailureBudgetIsRefusedWithoutHashing(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVProtocolFixture(t)
	url := webDAVTestURL(tenantx, spacex, "/")
	const clientAddr = "203.0.113.7:40000"
	optionsAs := func(username, secret string) int {
		req := httptest.NewRequest(http.MethodOptions, url, nil)
		req.RemoteAddr = clientAddr
		req.SetBasicAuth(username, secret)
		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)
		return rr.Code
	}

	for attempt := range webDAVClientFailureBudget {
		if got := optionsAs(fmt.Sprintf("unknown-%d", attempt), "wrong"); got != http.StatusUnauthorized {
			t.Fatalf("failed attempt %d: status %d, want 401", attempt, got)
		}
	}

	hashStarted := time.Now()
	accountutil.PasswordHash("secret", "salt")
	oneHash := time.Since(hashStarted)

	const refusedAttempts = 10
	refusedStarted := time.Now()
	for attempt := range refusedAttempts {
		if got := optionsAs(fmt.Sprintf("over-budget-%d", attempt), "wrong"); got != http.StatusUnauthorized {
			t.Fatalf("attempt over budget %d: status %d, want 401", attempt, got)
		}
	}
	if elapsed := time.Since(refusedStarted); elapsed > 3*oneHash {
		t.Fatalf("%d attempts over budget took %s, one hash takes %s: unknown usernames are still hashed",
			refusedAttempts, elapsed, oneHash)
	}

	if got := optionsAs(username, secret); got != http.StatusOK {
		t.Fatalf("valid credential from the same address: status %d, want 200", got)
	}
}
