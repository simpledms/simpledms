package dashboard

import (
	"log"
	"net/http"

	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// currentSessionHash identifies the session of the request, so that commands that sign out
// accounts can keep it.
func currentSessionHash(req *httpx.Request) (string, error) {
	cookie, err := req.Cookie(cookiex.SessionCookieName())
	if err != nil {
		log.Println(err)
		return "", e.NewHTTPErrorf(http.StatusBadRequest, "Invalid session cookie.")
	}
	return sessionmodel.HashValue(cookie.Value), nil
}
