package sso

import (
	"net/url"
	"strings"
	"time"

	"github.com/simpledms/simpledms/db/entmain"
)

const (
	sessionCheckInterval = 45 * time.Minute
	// Time in which commands still work, so that a check rarely interrupts a user who is filling
	// in a form. Together with the interval it limits how long a user who was disabled at the
	// provider keeps access.
	sessionCheckGrace = 15 * time.Minute
	// Wait after the provider could not be reached.
	sessionCheckRetry = 15 * time.Minute
)

// SessionCheck tells when the provider has to confirm the user of an SSO session again. The
// browser passes through the provider for it, which any provider supports without setup.
type SessionCheck struct {
	dueAt time.Time
}

func NewSessionCheck(sessionx *entmain.Session) SessionCheck {
	if sessionx.SSOCheckDueAt == nil {
		return SessionCheck{dueAt: sessionx.CreatedAt.Add(sessionCheckInterval)}
	}
	return SessionCheck{dueAt: *sessionx.SSOCheckDueAt}
}

// NextSessionCheckAt returns when a session is checked that the provider confirmed now.
func NextSessionCheckAt() time.Time {
	return time.Now().Add(sessionCheckInterval)
}

// IsDue reports whether the next page visit has to pass through the provider.
func (qq SessionCheck) IsDue() bool {
	return !time.Now().Before(qq.dueAt)
}

// IsOverdue reports whether the session gives no access anymore until the check.
func (qq SessionCheck) IsOverdue() bool {
	return !time.Now().Before(qq.dueAt.Add(sessionCheckGrace))
}

// LocalPath returns the path and query of a page to return to, or an empty string if the target
// could lead to another site.
func LocalPath(target string) string {
	if !isLocalURL(target) {
		return ""
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || strings.HasPrefix(parsed.Path, "//") {
		return ""
	}
	path := parsed.RequestURI()
	// Longer paths do not fit into the cookie of the sign-in attempt. Escaping can make them longer.
	if len(path) > 1500 {
		return ""
	}
	return path
}

// isLocalURL reports whether the target starts with a path. Browsers read "//" and "/\" as the
// start of another host. CodeQL knows functions with this name as a check for redirects.
func isLocalURL(target string) bool {
	return strings.HasPrefix(target, "/") &&
		!strings.HasPrefix(target, "//") &&
		!strings.HasPrefix(target, "/\\")
}
