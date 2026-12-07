package httpx

import (
	"net/http"
	"strings"
)

// SetDownloadSecurityHeaders must be used by every handler that serves uploaded bytes. It
// prevents active content, such as HTML or SVG scripts, from running with the viewer's
// session on the application origin.
func SetDownloadSecurityHeaders(header http.Header, mimeType string, isInline bool) {
	header.Set("X-Content-Type-Options", "nosniff")

	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	// Chromium refuses to render PDFs in sandboxed documents. The PDF viewer does not
	// execute document scripts with access to the application origin.
	if isInline && mediaType == "application/pdf" {
		return
	}
	header.Set("Content-Security-Policy", "sandbox")
}
