package mailer

import (
	"fmt"
	"html"

	"github.com/simpledms/simpledms/ctxx"
)

// *TextBlock is a simple text paragraph
type TextBlock struct {
	Text string
}

func (qq TextBlock) ToHTML(ctx ctxx.Context) string {
	// Text may contain user-provided values such as names or labels.
	return fmt.Sprintf("<p>%s</p>", html.EscapeString(qq.Text))
}

func (qq TextBlock) ToPlainText(ctx ctxx.Context) string {
	return qq.Text
}
