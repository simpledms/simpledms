package mailer

import (
	"fmt"

	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
)

// PasswordBlock displays a password in a styled box
type PasswordBlock struct {
	Password string
}

func NewPasswordBlock(password string) PasswordBlock {
	return PasswordBlock{
		Password: password,
	}
}

func (qq PasswordBlock) ToHTML(ctx ctxx.Context) string {
	return fmt.Sprintf(`<p>%s:</p>
<div class="password">%s</div>`, wx.T("Your temporary password is").String(ctx), qq.Password)
}

func (qq PasswordBlock) ToPlainText(ctx ctxx.Context) string {
	return fmt.Sprintf("%s: %s", wx.T("Your temporary password is").String(ctx), qq.Password)
}
