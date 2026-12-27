package httpx

import "mime"

// AttachmentDisposition returns the Content-Disposition header value that makes the browser save
// a response under filename.
func AttachmentDisposition(filename string) string {
	return mime.FormatMediaType("attachment", map[string]string{"filename": filename})
}
