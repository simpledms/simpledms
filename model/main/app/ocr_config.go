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

// SearchTextAttempts returns how often the service that provides the search text has failed for a
// file. Without Tika, that is Xberg, whose attempts are counted separately.
func (qq *OCRConfig) SearchTextAttempts(tikaAttempts, xbergAttempts int) int {
	if strings.TrimSpace(qq.TikaURL) == "" {
		return xbergAttempts
	}
	return tikaAttempts
}
