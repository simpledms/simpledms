package browse

import (
	"archive/zip"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/txx"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/model/main/common/filesource"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type UnzipArchiveCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[UnzipArchiveCmdData]
}

func NewUnzipArchiveCmd(infra *common.Infra, actions *Actions) *UnzipArchiveCmd {
	config := actionx.NewConfig(actions.Route("unzip-archive-cmd"), false).EnableManualTxManagement()
	return &UnzipArchiveCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
		FormHelper: autil.NewFormHelperX[UnzipArchiveCmdData](
			infra,
			config,
			widget.T("Unzip archive"),
			widget.T("Unzip"),
		),
	}
}

func (qq *UnzipArchiveCmd) Data(fileID string, deleteOnSuccess bool) *UnzipArchiveCmdData {
	return &UnzipArchiveCmdData{
		FileID:          fileID,
		DeleteOnSuccess: deleteOnSuccess,
	}
}

func (qq *UnzipArchiveCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[UnzipArchiveCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	var filem *filemodel.File
	// The transactions of the request are already closed, see EnableManualTxManagement.
	storedFile, err := txx.WithTenantReadSpaceTx(ctx.SpaceCtx(),
		func(readCtx *ctxx.SpaceContext) (*storedfilemodel.StoredFile, error) {
			var err error
			filem, err = qq.infra.FileRepo.Get(readCtx, data.FileID)
			if err != nil {
				return nil, err
			}
			if !filem.IsZIPArchive(readCtx) {
				return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Not a ZIP archive.")
			}
			return filem.CurrentVersion(readCtx)
		})
	if err != nil {
		return err
	}

	// Open the ZIP file using S3FileSystem
	zipFileReader, err := qq.infra.FileSystem().OpenFile(ctx, storedFile)
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not open ZIP archive.")
	}
	defer func() {
		err = zipFileReader.Close()
		if err != nil {
			log.Println(err)
		}
	}()

	tmpDirPath, err := os.MkdirTemp("", "simpledms-unzip-")
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not unzip the archive.")
	}

	tmpFile, err := os.CreateTemp(tmpDirPath, "archive-*.zip")
	if err != nil {
		log.Println(err)
		if removeErr := os.RemoveAll(tmpDirPath); removeErr != nil {
			log.Println(removeErr)
		}
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not unzip the archive.")
	}
	defer func() {
		err = tmpFile.Close()
		if err != nil {
			log.Println(err)
		}
		err = os.RemoveAll(tmpDirPath)
		if err != nil {
			log.Println(err)
		}
	}()

	tmpFileSize, err := io.Copy(tmpFile, zipFileReader)
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not unzip the archive.")
	}
	err = zipFileReader.Close()
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not unzip the archive.")
	}

	_, err = tmpFile.Seek(0, io.SeekStart)
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not unzip the archive.")
	}

	// Create a zip.Reader from the file
	// We need to read the entire file into memory because zip.Reader requires an io.ReaderAt
	// FIXME possible to stream zipFileReader instead of reading it into memory?
	/*zipData, err := io.ReadAll(zipFileReader)
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not read ZIP archive.")
	}*/

	// zipArchiveReader, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	zipArchiveReader, err := zip.NewReader(tmpFile, tmpFileSize)
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusBadRequest, "Could not read ZIP archive.")
	}

	zipArchiveTotalUncompressedSize, err := qq.unzipArchiveTotalUncompressedSize(zipArchiveReader.File)
	if err != nil {
		log.Println(err)
		return err
	}
	err = qq.infra.FileSystem().EnsureTenantStorageLimit(ctx, zipArchiveTotalUncompressedSize)
	if err != nil {
		log.Println(err)
		return err
	}

	// only used in non-folder mode
	parentDirID := filem.Data.ParentID

	isFolderMode := ctx.SpaceCtx().Space.IsFolderMode
	var folderPaths []string
	hasEmptyFiles := false

	preparedEntries, err := txx.WithTenantWriteSpaceTx(ctx.SpaceCtx(), func(writeCtx *ctxx.SpaceContext) ([]*unzipPreparedEntry, error) {
		entries := make([]*unzipPreparedEntry, 0, len(zipArchiveReader.File))

		for _, zippedFile := range zipArchiveReader.File {
			zippedName := qq.zippedName(zippedFile)
			folderPath := filepath.Dir(zippedName)
			if zippedFile.FileInfo().IsDir() {
				folderPath = zippedName
			}
			if isFolderMode {
				folderPaths = append(folderPaths, folderPath)
			}
			if zippedFile.FileInfo().IsDir() {
				continue
			}
			if zippedFile.UncompressedSize64 == 0 {
				hasEmptyFiles = true
				continue
			}

			// Refuses a name that already exists next to the archive. The names in folders are
			// checked when the files are added.
			prepare := qq.infra.FileSystem().PrepareFileUploadWithSource
			if isFolderMode && folderPath != "." {
				prepare = qq.infra.FileSystem().PrepareFileUploadIntentWithSource
			}
			prepared, err := prepare(
				writeCtx,
				filepath.Base(zippedName),
				parentDirID,
				false,
				filesource.SystemExtraction,
			)
			if err != nil {
				return nil, err
			}

			entries = append(entries, &unzipPreparedEntry{
				zipFile:    zippedFile,
				folderPath: folderPath,
				prepared:   prepared,
			})
		}

		return entries, nil
	})
	if err != nil {
		return err
	}

	refuse := func(err error) error {
		log.Println(err)
		for _, entry := range preparedEntries {
			qq.infra.FileSystem().HandlePreparedUploadFailure(
				ctx.SpaceCtx(), entry.prepared, nil, entry.result != nil,
			)
		}
		if _, isHTTPError := errors.AsType[*e.HTTPError](err); isHTTPError {
			return err
		}
		return e.NewHTTPErrorf(
			http.StatusInternalServerError,
			"The archive could not be unzipped. No files were added.",
		)
	}

	for _, entry := range preparedEntries {
		fileToSave, err := entry.zipFile.Open()
		if err != nil {
			return refuse(err)
		}

		uploadResult, err := qq.infra.FileSystem().UploadPreparedFileWithExpectedSize(
			ctx,
			fileToSave,
			entry.prepared,
			int64(entry.zipFile.UncompressedSize64),
		)
		_ = fileToSave.Close()
		if err != nil {
			return refuse(err)
		}

		entry.result = uploadResult
	}

	_, err = txx.WithFreshAuthorizedTenantWriteSpaceTx(ctx.SpaceCtx(), func(writeCtx *ctxx.SpaceContext) (*struct{}, error) {
		totalUploadedBytes, err := qq.unzipPreparedEntriesTotalUploadedSize(preparedEntries)
		if err != nil {
			return nil, err
		}
		err = qq.infra.FileSystem().EnsureTenantStorageLimit(writeCtx, totalUploadedBytes)
		if err != nil {
			return nil, err
		}

		// in the same transaction as the files, so that no folders stay if a file fails
		folderIDs, err := qq.createFolders(writeCtx, parentDirID, folderPaths)
		if err != nil {
			return nil, err
		}

		for _, entry := range preparedEntries {
			if isFolderMode {
				entry.prepared.ParentDirFileID = folderIDs[entry.folderPath]
			}
			err := qq.infra.FileSystem().FinalizePreparedUploadWithoutMime(writeCtx, entry.prepared, entry.result)
			if err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	if err != nil {
		return refuse(err)
	}
	for _, entry := range preparedEntries {
		if _, err := qq.infra.FileSystem().UpdateMimeTypeAfterFinalization(
			ctx.SpaceCtx(),
			true,
			entry.prepared.StoredFileID,
		); err != nil {
			log.Println(err)
		}
	}

	// If DeleteOnSuccess is true, mark the ZIP file as deleted
	isArchiveKept := false
	if data.DeleteOnSuccess {
		_, err = txx.WithTenantWriteSpaceTx(ctx.SpaceCtx(), func(writeCtx *ctxx.SpaceContext) (*struct{}, error) {
			writeCtx.TTx.File.UpdateOneID(filem.Data.ID).
				SetDeletedAt(time.Now()).
				SetDeleter(writeCtx.SpaceCtx().User).
				ExecX(writeCtx)
			return nil, nil
		})
		if err != nil {
			log.Println(err)
			isArchiveKept = true
			rw.AddRenderables(
				widget.NewSnackbarf("Archive unzipped, but it could not be deleted.").SetIsError(true),
			)
		}
	}

	rw.Header().Set("HX-Trigger", event.ZIPArchiveUnzipped.String())
	if !isArchiveKept {
		snackbar := widget.NewSnackbarf("Archive unzipped.")
		if hasEmptyFiles {
			snackbar = widget.NewSnackbarf("Archive unzipped. Empty files were left out.")
		}
		rw.AddRenderables(snackbar)
	}

	return nil
}

// zippedName returns the path of the file in the archive. The Explorer of Windows writes it in the
// code page of MS-DOS, which archive/zip leaves to the caller. macOS writes letters such as ü as u
// and dots, which a search for ü would not find.
func (qq *UnzipArchiveCmd) zippedName(zippedFile *zip.File) string {
	if utf8.ValidString(zippedFile.Name) {
		return norm.NFC.String(zippedFile.Name)
	}
	name, err := charmap.CodePage850.NewDecoder().String(zippedFile.Name)
	if err != nil {
		log.Println(err)
		return zippedFile.Name
	}
	return name
}

// createFolders creates the folders that do not exist yet and returns the ID of each by its path.
func (qq *UnzipArchiveCmd) createFolders(
	ctx *ctxx.SpaceContext, parentDirID int64, folderPaths []string,
) (map[string]int64, error) {
	folderIDs := make(map[string]int64, len(folderPaths))
	if len(folderPaths) == 0 {
		return folderIDs, nil
	}
	parentDir, err := ctx.Space.QueryFiles().Where(file.ID(parentDirID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	for _, folderPath := range folderPaths {
		if _, isCreated := folderIDs[folderPath]; isCreated {
			continue
		}
		folder, err := qq.infra.FileSystem().MakeDirAllIfNotExists(ctx, parentDir, folderPath)
		if err != nil {
			return nil, err
		}
		folderIDs[folderPath] = folder.ID
	}
	return folderIDs, nil
}

func (qq *UnzipArchiveCmd) unzipArchiveTotalUncompressedSize(zipFiles []*zip.File) (int64, error) {
	var total uint64
	for _, zippedFile := range zipFiles {
		if zippedFile.FileInfo().IsDir() {
			continue
		}
		if zippedFile.UncompressedSize64 > uint64(math.MaxInt64) {
			return 0, e.NewHTTPErrorf(http.StatusRequestEntityTooLarge, "Archive is too large.")
		}
		if total > uint64(math.MaxInt64)-zippedFile.UncompressedSize64 {
			return 0, e.NewHTTPErrorf(http.StatusRequestEntityTooLarge, "Archive is too large.")
		}

		total += zippedFile.UncompressedSize64
	}

	return int64(total), nil
}

func (qq *UnzipArchiveCmd) unzipPreparedEntriesTotalUploadedSize(preparedEntries []*unzipPreparedEntry) (int64, error) {
	var total int64
	for _, entry := range preparedEntries {
		if entry.result == nil || entry.result.FileSize < 0 {
			return 0, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not verify archive size.")
		}
		if total > math.MaxInt64-entry.result.FileSize {
			return 0, e.NewHTTPErrorf(http.StatusRequestEntityTooLarge, "Archive is too large.")
		}

		total += entry.result.FileSize
	}

	return total, nil
}
