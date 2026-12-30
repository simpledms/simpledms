package cookiex

import (
	"log"
	"net/http"
	"time"

	gonanoid "github.com/matoous/go-nanoid"

	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// TODO find a better location, but is kind of a path...
func SessionCookieName() string {
	return "simpledms_session"
}

// IMPORTANT
// caller must add cookie to database
func SetSessionCookie(rw httpx.ResponseWriter, req *httpx.Request, isTemporarySession, allowInsecureCookies bool) (*http.Cookie, error) {
	expires := time.Time{} // session based
	if !isTemporarySession {
		expires = time.Now().Add(time.Hour * 24 * 14) // 2 weeks
	}
	return setSessionCookie(rw, req, expires, allowInsecureCookies)
}

// SetSSOSessionCookie sets a session cookie that must not be renewed, so that the identity
// provider is asked again every day.
//
// IMPORTANT
// caller must add cookie to database
func SetSSOSessionCookie(rw httpx.ResponseWriter, req *httpx.Request, allowInsecureCookies bool) (*http.Cookie, error) {
	return setSessionCookie(rw, req, time.Now().Add(time.Hour*12), allowInsecureCookies)
}

func setSessionCookie(rw httpx.ResponseWriter, req *httpx.Request, expires time.Time, allowInsecureCookies bool) (*http.Cookie, error) {
	// TODO check that no session exists for this user yet? what about mobile and desktop?
	//		probably not a good idea

	cookie, err := req.Cookie(SessionCookieName())
	if err == nil {
		// only return if cookie is set and is valid
		if errx := cookie.Valid(); errx == nil {
			return nil, e.NewHTTPErrorf(http.StatusBadRequest, "You are already signed in. Please reload the page.")
		}
	}

	// TODO what is a good length?
	sessionID, err := gonanoid.Generate("_-0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", 64)
	if err != nil {
		log.Println(err)
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not generate session id.")
	}

	return RefreshSessionCookie(rw, sessionID, expires, allowInsecureCookies), nil
}

// IMPORTANT
// caller must remove cookie from database
func InvalidateSessionCookie(rw httpx.ResponseWriter, allowInsecureCookie bool) {
	secure := !allowInsecureCookie

	// IMPORTANT if changed, cookie creation in SignIn has to be changed too
	http.SetCookie(rw, &http.Cookie{
		Name:     SessionCookieName(),
		Value:    "",
		Path:     "/",
		MaxAge:   -1, // deletes cookie
		HttpOnly: true,
		Secure:   secure,
		SameSite: sessionCookieSameSiteMode(allowInsecureCookie),
	})
}

// IMPORTANT
// caller must update session in db, so that it doesn't get deleted by scheduler
//
// only value is available when reading a cookie from a request;
// thus renewal cookie must be reconstructed;
// expiresAt must be read from database
// Cookie attributes are always refreshed; the bool reports whether expiry changed
// and the caller must update the session record.
func RenewSessionCookie(
	rw httpx.ResponseWriter,
	value string,
	expiresAt time.Time,
	allowInsecureCookies bool,
) (*http.Cookie, bool) {
	// renew cookie if it expires in less than 13 days
	now := time.Now()
	isRenewed := !expiresAt.IsZero() && !expiresAt.After(now.Add(time.Hour*24*13))
	if isRenewed {
		expiresAt = now.Add(time.Hour * 24 * 14)
	}

	// Requests do not carry SameSite metadata. Refresh attributes even when expiry
	// renewal is not due, so existing Lax cookies migrate when the app opens.
	return RefreshSessionCookie(rw, value, expiresAt, allowInsecureCookies), isRenewed
}

// RefreshSessionCookie writes the cookie with the current attributes and the given expiry.
func RefreshSessionCookie(
	rw httpx.ResponseWriter,
	value string,
	expiresAt time.Time,
	allowInsecureCookies bool,
) *http.Cookie {
	secure := !allowInsecureCookies

	cookie := &http.Cookie{
		Name:   SessionCookieName(),
		Value:  value,
		Quoted: false, // TODO?

		Path:   "/",
		Domain: "",
		// expires instead of max age because with maxAge it is not possible
		// to find out how to long the cookie is valid which is important for renewal
		Expires: expiresAt,

		MaxAge:   0,
		Secure:   secure,
		HttpOnly: true,
		SameSite: sessionCookieSameSiteMode(allowInsecureCookies),
	}

	http.SetCookie(rw, cookie)
	return cookie
}

func sessionCookieSameSiteMode(allowInsecureCookies bool) http.SameSite {
	if allowInsecureCookies {
		// Browsers reject SameSite=None cookies without Secure.
		return http.SameSiteLaxMode
	}
	// Native share-target POSTs need the cookie on the initial navigation. Lax can
	// omit it and send the user to the dashboard instead. CrossOriginProtection on
	// the server handler chain rejects unsafe cross-origin browser requests.
	return http.SameSiteNoneMode
}

func DeletableAt(cookie *http.Cookie) time.Time {
	if cookie.Expires.IsZero() {
		// kill temporary sessions after 12 hours
		// TODO what is a good value? should be communicated in login form
		return time.Now().Add(time.Hour * 12)
	}
	return cookie.Expires
}
