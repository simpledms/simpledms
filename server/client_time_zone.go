package server

import (
	"net/http"
)

// timeZoneCookieName is also set in base.gohtml.
const timeZoneCookieName = "simpledms_timezone"

// clientTimeZone returns the IANA name of the browser's time zone, or an empty string if the
// browser did not tell it yet. HTMX requests send it as header, full page loads only as cookie.
func clientTimeZone(req *http.Request) string {
	if timeZone := req.Header.Get("X-Client-Timezone"); timeZone != "" {
		return timeZone
	}
	cookie, err := req.Cookie(timeZoneCookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}
