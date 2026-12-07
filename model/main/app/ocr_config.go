package app

type OCRConfig struct {
	TikaURL        string // optional, fallback for formats Xberg does not support
	XbergURL       string // optional, preferred over Tika if both are configured
	GotenbergURL   string // optional, disables PDF preview conversion when empty
	MaxFileSizeMiB int64
}
