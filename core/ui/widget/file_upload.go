package widget

import (
	"strings"

	"github.com/simpledms/simpledms/util/fileutil"
)

type FileUpload struct {
	Widget[FileUpload]
	Endpoint           string
	ParentDirID        string
	FileID             string
	AddToInbox         bool
	MaxUploadSizeBytes int64
	Hint               *Text
}

// GetNote returns the text below the upload area.
func (qq *FileUpload) GetNote() string {
	var parts []string
	if qq.Hint != nil {
		parts = append(parts, qq.Hint.String(qq.GetContext()))
	}
	if qq.MaxUploadSizeBytes > 0 {
		parts = append(parts, Tf(
			"Maximum file size: %s.", fileutil.FormatSize(qq.MaxUploadSizeBytes),
		).String(qq.GetContext()))
	}
	return strings.Join(parts, " ")
}

func (qq *FileUpload) GetEndpoint() string {
	if qq.Endpoint != "" {
		return qq.Endpoint
	}
	return "/-/browse/upload-file-cmd"
}
