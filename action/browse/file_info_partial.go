package browse

import (
	"fmt"
	"strings"

	"entgo.io/ent/dialect/sql"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/timex"
)

type FileInfoPartialData struct {
	FileID string
}

type FileInfoPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewFileInfoPartial(infra *common.Infra, actions *Actions) *FileInfoPartial {
	config := actionx.NewConfig(
		actions.Route("file-info-partial"),
		true,
	)
	return &FileInfoPartial{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *FileInfoPartial) Data(fileID string) *FileInfoPartialData {
	return &FileInfoPartialData{
		FileID: fileID,
	}
}

func (qq *FileInfoPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FileInfoPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		qq.Widget(ctx, data),
	)
}

func (qq *FileInfoPartial) Widget(ctx ctxx.Context, data *FileInfoPartialData) *widget.ScrollableContent {
	filem := qq.infra.FileRepo.GetX(ctx, data.FileID) // TODO inject?
	currentVersion := filem.CurrentVersionX(ctx)      //nolint:staticcheck // Widget has no error result.

	ocrSucceededAt := widget.Tu("-")
	hasOCRSuccess := filem.HasOCRSuccess(ctx)
	if hasOCRSuccess {
		ocrSucceededAt = widget.Tu(timex.NewDateTime(*filem.Data.OcrSuccessAt).String(ctx.MainCtx().LanguageBCP47))
	}

	markdownExtractedAt := widget.Tu("-")
	hasMarkdownSuccess := filem.HasOCRMarkdownSuccess(ctx)
	if hasMarkdownSuccess {
		markdownExtractedAt = widget.Tu(
			timex.NewDateTime(*filem.Data.OcrMarkdownSuccessAt).String(ctx.MainCtx().LanguageBCP47),
		)
	}

	contentSHA256 := widget.Tu("-")
	if currentVersion.Data.ContentSha256 != "" {
		contentSHA256 = widget.Tu(currentVersion.Data.ContentSha256)
	}

	items := []*widget.ListItem{
		{
			Headline:       widget.T("Source"),
			SupportingText: autil.FileSourceLabel(filem.Data.Source),
		},
		{
			Headline:       widget.T("File size"),
			SupportingText: widget.Tu(currentVersion.SizeString()),
		},
		{
			Headline:       widget.T("MIME type"),
			SupportingText: widget.Tu(currentVersion.Data.MimeType),
		},
		{
			Headline:       widget.T("SHA-256 hash"),
			SupportingText: contentSHA256,
		},
		{
			Headline:       widget.T("Original filename"),
			SupportingText: widget.Tu(currentVersion.Data.Filename),
		},
		{
			Headline:       widget.T("Uploaded at"),
			SupportingText: widget.Tu(timex.NewDateTime(filem.Data.CreatedAt).String(ctx.MainCtx().LanguageBCP47)),
		},
		{
			Headline:       widget.T("Version"),
			SupportingText: qq.versionLabel(ctx, filem),
		},
		{
			Headline:       widget.T("Current version uploaded at"),
			SupportingText: widget.Tu(timex.NewDateTime(currentVersion.Data.CreatedAt).String(ctx.MainCtx().LanguageBCP47)),
		},
		/*
			{
				Headline:       wx.T("Uploaded by"),
				SupportingText: wx.T(filem.Data.UpdatedBy),
			},
		*/
		autil.OCRInfoListItem(
			widget.T("OCR succeeded at"),
			hasOCRSuccess,
			ocrSucceededAt,
			qq.actions.OCRContentDialog.ModalLinkAttrs(data.FileID),
		),
		// TODO last editied at/by (based on version)
		// TODO copied to final location?
	}

	// without Xberg, the row would always be empty
	if hasMarkdownSuccess || strings.TrimSpace(qq.infra.SystemConfig().OCR().XbergURL) != "" {
		items = append(items, autil.OCRInfoListItem(
			widget.T("Markdown extracted at"),
			hasMarkdownSuccess,
			markdownExtractedAt,
			qq.actions.OCRContentDialog.MarkdownModalLinkAttrs(data.FileID),
		))
	}

	if !filem.Data.DeletedAt.IsZero() {
		// order is good, because oriented on lifecycle
		items = append(items, []*widget.ListItem{
			{
				Headline:       widget.T("Deleted at"),
				SupportingText: widget.T(timex.NewDateTime(filem.Data.DeletedAt).String(ctx.MainCtx().LanguageBCP47)),
			},
			/* TODO
			{
				Headline:       wx.T("Deleted by"),
				SupportingText: wx.T(""),
			},
			*/
		}...)

	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.ID(),
		},
		GapY: true,
		Children: &widget.List{
			Widget: widget.Widget[widget.List]{
				ID: "fileInfoList",
			},
			Children: items,
		},
		MarginY: true,
	}
}

func (qq *FileInfoPartial) versionLabel(ctx ctxx.Context, filem *filemodel.File) *widget.Text {
	versionData := filem.Data.QueryFileVersions().Order(fileversion.ByVersionNumber(sql.OrderDesc())).FirstX(ctx)
	return widget.Tu(fmt.Sprintf("%d", versionData.VersionNumber))
}

func (qq *FileInfoPartial) ID() string {
	return "fileInfo"
}
