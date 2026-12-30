package server

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// Many devices show the text of a failed request, so it has to say what went wrong.
func TestWebDAVErrorsNameTheirReason(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)

	for name, test := range map[string]struct {
		method     string
		path       string
		body       string
		mutate     func(*http.Request)
		wantStatus int
		wantReason string
	}{
		"subfolder": {
			method: "PUT", path: "/Inbox/2026/scan.pdf", body: "scan",
			wantStatus: http.StatusConflict, wantReason: "directly to /Inbox/",
		},
		"incomplete": {
			method: "PUT", path: "/Inbox/scan.pdf", body: "scan",
			mutate:     func(req *http.Request) { req.ContentLength = 100 },
			wantStatus: http.StatusBadRequest, wantReason: "incomplete",
		},
		"forbidden character": {
			method: "PUT", path: "/Inbox/Scan%2009%3A15.pdf", body: "scan",
			wantStatus: http.StatusConflict, wantReason: "This name is not allowed.",
		},
		"rename to a long name": {
			method: "MOVE", path: "/Inbox/scan.pdf",
			mutate: func(req *http.Request) {
				req.Header.Set("Destination", webDAVTestURL(
					tenantx, spacex, "/Inbox/"+strings.Repeat("a", 256),
				))
			},
			wantStatus: http.StatusConflict, wantReason: "This name is too long.",
		},
		"rename of an unknown file": {
			method: "MOVE", path: "/Inbox/unknown.pdf",
			mutate: func(req *http.Request) {
				req.Header.Set("Destination", webDAVTestURL(tenantx, spacex, "/Inbox/new.pdf"))
			},
			wantStatus: http.StatusConflict, wantReason: "still in the Inbox",
		},
	} {
		t.Run(name, func(t *testing.T) {
			response := webDAVRequest(
				t, harness, username, secret, test.method,
				webDAVTestURL(tenantx, spacex, test.path), strings.NewReader(test.body), test.mutate,
			)
			if response.Code != test.wantStatus ||
				!strings.Contains(response.Body.String(), test.wantReason) {
				t.Fatalf(
					"expected %d with %q, got %d: %s",
					test.wantStatus, test.wantReason, response.Code, response.Body,
				)
			}
		})
	}
}

// Asking for another password doesn't help while a client is blocked.
func TestWebDAVBlockedClientIsToldToWait(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVProtocolFixture(t)
	options := func(password string) (int, http.Header) {
		response := webDAVRequest(
			t, harness, username, password, http.MethodOptions,
			webDAVTestURL(tenantx, spacex, "/"), nil, nil,
		)
		return response.Code, response.Header()
	}
	for range 10 {
		if status, _ := options("wrong"); status != http.StatusUnauthorized {
			t.Fatalf("expected 401 below the limit, got %d", status)
		}
	}
	status, header := options(secret)
	seconds, err := strconv.Atoi(header.Get("Retry-After"))
	if status != http.StatusTooManyRequests || err != nil || seconds < 1 {
		t.Fatalf("expected 429 with a waiting time, got %d %q", status, header.Get("Retry-After"))
	}
}
