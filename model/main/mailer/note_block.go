package mailer

import (
	"fmt"

	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
)

// NoteBlock displays a highlighted note
type NoteBlock struct {
	Text string
}

func (qq NoteBlock) ToHTML(ctx ctxx.Context) string {
	return fmt.Sprintf(`<div class="note">
    <p><strong>%s:</strong> %s</p>
</div>`, wx.T("Note").String(ctx), qq.Text)
}

func (qq NoteBlock) ToPlainText(ctx ctxx.Context) string {
	return fmt.Sprintf("%s: %s", wx.T("Note").String(ctx), qq.Text)
}
