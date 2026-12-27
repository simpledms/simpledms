package browse

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type FileVersionUploadDialog struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewFileVersionUploadDialog(infra *common.Infra, actions *Actions) *FileVersionUploadDialog {
	config := actionx.NewConfig(actions.Route("file-version-upload-dialog"), true)
	return &FileVersionUploadDialog{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *FileVersionUploadDialog) Data(fileID string) *FileVersionUploadDialogData {
	return &FileVersionUploadDialogData{
		FileID: fileID,
	}
}

func (qq *FileVersionUploadDialog) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FileVersionUploadDialogData](rw, req, ctx)
	if err != nil {
		return err
	}

	maxUploadSizeBytes := int64(0)
	nilableUploadLimitBytes, err := qq.infra.FileSystem().NilableEffectiveUploadSizeLimitBytes(ctx)
	if err != nil {
		return err
	}
	if nilableUploadLimitBytes != nil {
		maxUploadSizeBytes = *nilableUploadLimitBytes
	}

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		&widget.Dialog{
			Layout:       widget.DialogLayoutStable,
			Headline:     widget.T("Upload new version"),
			IsOpenOnLoad: true,
			Child: &widget.FileUpload{
				Endpoint:           qq.actions.UploadFileVersionCmd.Endpoint(),
				FileID:             data.FileID,
				MaxUploadSizeBytes: maxUploadSizeBytes,
				Hint: widget.T(
					"The file is renamed to the name of the new version.",
				),
			},
		},
	)
}
