package mailer

import (
	"github.com/simpledms/simpledms/ctxx"
)

// ContentBlock represents a block of content in the email
type ContentBlock interface {
	ToHTML(ctx ctxx.Context) string
	ToPlainText(ctx ctxx.Context) string
}
