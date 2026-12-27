package app

import "strings"

type OCRConfig struct {
	TikaURL        string // optional, fallback for formats Xberg does not support
	XbergURL       string // optional, preferred over Tika if both are configured
	GotenbergURL   string // optional, disables PDF preview conversion when empty
	MaxFileSizeMiB int64
}

// IsConfigured reports whether a service for text recognition is available.
func (qq *OCRConfig) IsConfigured() bool {
	return strings.TrimSpace(qq.TikaURL) != "" || strings.TrimSpace(qq.XbergURL) != ""
}
