package mailer

import (
	"fmt"

	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
)

// ExpiryBlock displays when the password expires
type ExpiryBlock struct {
	ExpiresAt string
}

func NewExpiryBlock(expiresAt string) ExpiryBlock {
	return ExpiryBlock{
		ExpiresAt: expiresAt,
	}
}

func (qq ExpiryBlock) ToHTML(ctx ctxx.Context) string {
	return fmt.Sprintf(`<p>%s: <strong>%s</strong></p>`, wx.T("It expires at").String(ctx), qq.ExpiresAt)
}

func (qq ExpiryBlock) ToPlainText(ctx ctxx.Context) string {
	return fmt.Sprintf("%s: %s", wx.T("It expires at").String(ctx), qq.ExpiresAt)
}
