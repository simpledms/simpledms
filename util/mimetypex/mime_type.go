package mimetypex

import (
	"path/filepath"
	"strings"
)

// Resolve returns a stored MIME type or infers one from the filename.
func Resolve(mimeType, filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch strings.TrimSpace(mimeType) {
	case "":
		if ext == ".txt" {
			return "text/plain; charset=utf-8"
		}
		return "application/octet-stream"
	case "audio/wave": // from http.DetectContentType, unknown to browsers
		return "audio/wav"
	case "application/ogg": // the container of sound and videos
		if ext == ".ogv" {
			return "video/ogg"
		}
		return "audio/ogg"
	default:
		return mimeType
	}
}
