package sso

import (
	"errors"
	"net/http"
	"sync/atomic"
)

// outageRecorder remembers whether the provider could not be reached. The OIDC library drops the
// cause when it cannot load the signing keys.
type outageRecorder struct {
	next      http.RoundTripper
	hasOutage atomic.Bool
}

func newOutageRecorder(next http.RoundTripper) *outageRecorder {
	return &outageRecorder{next: next}
}

func (qq *outageRecorder) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := qq.next.RoundTrip(request)
	// Users choose the code of a token request, so its failure proves no outage.
	if err != nil && request.Method == http.MethodGet && !errors.Is(err, ErrInvalidIssuer) {
		qq.hasOutage.Store(true)
	}
	return response, err
}
