package server

import (
	"net/http"
	"time"

	"github.com/gorilla/handlers"

	"github.com/simpledms/simpledms/util/recoverx"
)

const (
	readHeaderTimeout = 20 * time.Second
	idleTimeout       = 2 * time.Minute
	// http2WriteByteTimeout starts over when the connection accepts data. A client that reads slowly
	// can take minutes to make room in the buffers.
	http2WriteByteTimeout = 10 * time.Minute
)

// newHTTPServer is used for every listener, including maintenance mode and autocert.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:    addr,
		Handler: handler,
		// Body timeouts would abort large uploads and downloads. Bound header reads and
		// idle keep-alive connections so that slow or idle clients cannot hold
		// connections open indefinitely; without IdleTimeout, idle connections never expire.
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		HTTP2:             &http.HTTP2Config{WriteByteTimeout: http2WriteByteTimeout},
	}
}

// newPublicHandler wraps the app and maintenance handlers with compression, panic
// recovery, and security headers.
func newPublicHandler(next http.Handler) http.Handler {
	return handlers.CompressHandler(
		recoveryHandler(
			securityHeadersHandler(next),
			// handlers.LoggingHandler(),
		),
	)
}

// recoveryHandler replaces handlers.RecoveryHandler, which also recovers http.ErrAbortHandler.
// net/http must receive it to abort a response that has already started, for example a
// streamed download, instead of completing it as if it were successful.
func recoveryHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			if recovered == http.ErrAbortHandler {
				panic(recovered)
			}
			recoverx.LogPanic("HTTP request", recovered)
			rw.WriteHeader(http.StatusInternalServerError)
		}()

		next.ServeHTTP(rw, req)
	})
}

// securityHeadersHandler sets defaults for every response. Handlers serving uploaded
// files additionally sandbox active content.
func securityHeadersHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		// The app embeds its own previews only; deny framing by other origins (clickjacking).
		rw.Header().Set("X-Frame-Options", "SAMEORIGIN")
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		// The app is not public content; keep every page out of search results. A robots.txt
		// disallow would hide this header from crawlers and still let linked URLs be indexed.
		setNoIndexHeader(rw)
		next.ServeHTTP(rw, req)
	})
}
