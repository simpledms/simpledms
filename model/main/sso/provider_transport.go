package sso

import (
	"io"
	"net/http"
)

// Provider documents and tokens are a few kilobytes.
const maxProviderResponseBytes = 1 << 20

// providerTransport applies the URL rules to every request to a provider, including the
// endpoints its configuration names and redirects, and limits the response size. Server errors
// count as an outage, except for the token endpoint, where a user can send any code.
type providerTransport struct {
	client *OIDCClient
	next   http.RoundTripper
}

func (qq *providerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := qq.client.validateURL(request.URL); err != nil {
		return nil, err
	}
	response, err := qq.next.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if request.Method == http.MethodGet && response.StatusCode >= http.StatusInternalServerError {
		_ = response.Body.Close()
		return nil, ErrProviderUnreachable
	}
	response.Body = struct {
		io.Reader
		io.Closer
	}{
		Reader: io.LimitReader(response.Body, maxProviderResponseBytes),
		Closer: response.Body,
	}
	return response, nil
}
