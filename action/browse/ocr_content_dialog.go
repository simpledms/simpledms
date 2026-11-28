package browse

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

// OCRContentDialogData identifies the file whose OCR content is shown. IsMarkdown selects the
// Xberg markdown instead of the search content.
type OCRContentDialogData struct {
	FileID     string
	IsMarkdown bool
}

// OCRContentDialog renders raw OCR content or Xberg markdown in a read-only dialog.
type OCRContentDialog struct {
	infra *common.Infra
	*actionx.Config
}

// NewOCRContentDialog creates the OCR content dialog action.
func NewOCRContentDialog(infra *common.Infra, actions *Actions) *OCRContentDialog {
	return &OCRContentDialog{
		infra:  infra,
		Config: actionx.NewConfig(actions.Route("ocr-content-dialog"), true),
	}
}

// Data returns request data for the given file.
func (qq *OCRContentDialog) Data(fileID string, isMarkdown bool) *OCRContentDialogData {
	return &OCRContentDialogData{
		FileID:     fileID,
		IsMarkdown: isMarkdown,
	}
}

// ModalLinkAttrs returns attributes that load the OCR content dialog for the given file.
func (qq *OCRContentDialog) ModalLinkAttrs(fileID string) widget.HTMXAttrs {
	return qq.modalLinkAttrs(fileID, false)
}

// MarkdownModalLinkAttrs returns attributes that load the Xberg markdown dialog for the file.
func (qq *OCRContentDialog) MarkdownModalLinkAttrs(fileID string) widget.HTMXAttrs {
	return qq.modalLinkAttrs(fileID, true)
}

func (qq *OCRContentDialog) modalLinkAttrs(fileID string, isMarkdown bool) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost:        qq.Endpoint(),
		HxVals:        util.JSON(qq.Data(fileID, isMarkdown)),
		LoadInPopover: true,
	}
}

// Handler renders the requested file's OCR content.
func (qq *OCRContentDialog) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormData[OCRContentDialogData](rw, req, ctx)
	if err != nil {
		return err
	}

	filex, err := qq.infra.FileRepo.GetWithDeleted(ctx, data.FileID)
	if err != nil {
		return err
	}

	headline := widget.Tu("OCR")
	content := filex.Data.OcrContent
	if data.IsMarkdown {
		headline = widget.Tu("Markdown")
		content = filex.Data.OcrMarkdown
	}
	return qq.infra.Renderer().Render(
		rw,
		ctx,
		&widget.Dialog{
			Layout:       widget.DialogLayoutStable,
			Width:        widget.DialogWidthWide,
			Headline:     headline,
			IsOpenOnLoad: true,
			Child: &widget.TextArea{
				Value:      content,
				Rows:       20,
				StyleType:  widget.TextAreaStyleTypeFullHeight,
				IsReadonly: true,
			},
		},
	)
}
