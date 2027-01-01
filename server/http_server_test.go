package server

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/util/httpx"
)

func TestNewPublicHandlerDeniesCrossOriginFramingAndSniffing(t *testing.T) {
	handler := newPublicHandler(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusNoContent)
	}))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rr.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("X-Frame-Options = %q", got)
	}
	if got := rr.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
}

// The app, including its sign-in, legal, and maintenance pages, must stay out of search results.
func TestNewPublicHandlerMarksEveryResponseNoIndex(t *testing.T) {
	statuses := []int{http.StatusOK, http.StatusNotFound, http.StatusServiceUnavailable}
	for _, status := range statuses {
		t.Run(http.StatusText(status), func(t *testing.T) {
			handler := newPublicHandler(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
				rw.WriteHeader(status)
			}))
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))

			if got := rr.Header().Get("X-Robots-Tag"); got != "noindex" {
				t.Fatalf("X-Robots-Tag = %q, want noindex", got)
			}
		})
	}
}

func TestNewPublicHandlerAbortsStartedResponseOnErrAbortHandler(t *testing.T) {
	server := httptest.NewServer(newPublicHandler(http.HandlerFunc(
		func(rw http.ResponseWriter, _ *http.Request) {
			rw.Header().Set("Content-Type", "application/zip")
			rw.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(rw, "partial archive")
			if err := http.NewResponseController(rw).Flush(); err != nil {
				t.Errorf("flush: %v", err)
			}
			panic(http.ErrAbortHandler)
		},
	)))
	defer server.Close()

	resp, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected started response with status %d, got %d", http.StatusOK, resp.StatusCode)
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Fatal("expected aborted response body, got a complete response")
	}
}

// Without a write deadline, a client that stops reading keeps a download running forever.
func TestDownloadsCanLimitHowLongTheyWaitForTheClient(t *testing.T) {
	server := httptest.NewServer(newPublicHandler(http.HandlerFunc(
		func(rw http.ResponseWriter, _ *http.Request) {
			err := http.NewResponseController(httpx.NewResponseWriter(rw)).
				SetWriteDeadline(time.Now().Add(time.Minute))
			if err != nil {
				t.Errorf("set write deadline: %v", err)
			}
		},
	)))
	defer server.Close()
	resp, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.Header.Get("Vary") != "Accept-Encoding" || resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, headers %v", resp.StatusCode, resp.Header)
	}
}

func TestNewPublicHandlerRecoversOtherPanicsWithInternalServerError(t *testing.T) {
	var output strings.Builder
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	const privateValue = "private-request-data"
	handler := newPublicHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(privateValue)
	}))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected status %d, got %d", http.StatusInternalServerError, rr.Code)
	}
	if strings.Contains(output.String(), privateValue) || strings.Contains(rr.Body.String(), privateValue) {
		t.Error("recovery exposed the panic value")
	}
	if !strings.Contains(output.String(), "panic_type=string") {
		t.Error("missing panic type in the server log")
	}
}

// Without header and idle timeouts, slow or idle clients keep connections open
// indefinitely (Slowloris). Body timeouts are intentionally unset for large transfers.
func TestNewHTTPServerBoundsHeaderAndIdleTimeButNotBodies(t *testing.T) {
	server := newHTTPServer(":0", http.NotFoundHandler())

	if server.ReadHeaderTimeout <= 0 {
		t.Fatal("expected a read header timeout")
	}
	if server.IdleTimeout <= 0 {
		t.Fatal("expected an idle timeout; zero falls back to the unset ReadTimeout")
	}
	if server.ReadTimeout != 0 || server.WriteTimeout != 0 {
		t.Fatal("body timeouts would abort large uploads and downloads")
	}
	// The write deadline of a download cannot end it over HTTP/2 while the connection itself is blocked.
	if server.HTTP2 == nil || server.HTTP2.WriteByteTimeout <= 0 {
		t.Fatal("expected a timeout for HTTP/2 connections that the client stopped reading")
	}
}
