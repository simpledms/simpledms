package browse

import (
	"archive/zip"

	"github.com/simpledms/simpledms/model/tenant/filesystem"
)

type unzipPreparedEntry struct {
	zipFile    *zip.File
	folderPath string
	prepared   *filesystem.PreparedUpload
	result     *filesystem.PreparedUploadResult
}
