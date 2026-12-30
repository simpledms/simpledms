package webdav

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/webdav"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/storedfile"
	enttenantwebdavresource "github.com/simpledms/simpledms/db/enttenant/webdavresource"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	webdavresourcemodel "github.com/simpledms/simpledms/model/tenant/webdavresource"
	"github.com/simpledms/simpledms/util/filenamex"
	"github.com/simpledms/simpledms/util/namex"
)

const (
	webDAVResourceHeartbeatInterval = 30 * time.Second
	webDAVResourceHeartbeatTimeout  = 2 * time.Second
	webDAVCleanupTimeout            = 30 * time.Second
)

type webDAVUploadFile struct {
	requestCtx *webDAVRequestContext
	resourceID int64
	prepared   *filesystem.PreparedUpload
	uploadCtx  *ctxx.SpaceContext
	// see webDAVReservation
	nilablePreviousAlias *enttenant.WebDAVResource
	pipeReader           *io.PipeReader
	pipeWriter           *io.PipeWriter
	done                 chan error
	nextBeat             time.Time
	written              int64
	closed               bool
}

func (qq *webDAVUploadFile) upload() {
	var err error
	isFinalized := false
	defer func() {
		if r := recover(); r != nil {
			// Log only the type and stack; the recovered value may contain request or file data.
			log.Printf("webdav upload panic; panic_type=%T stack=%s", r, debug.Stack())
			// Once finalized, the temporary object is the only copy of the file until the
			// scheduler copies it, so a later panic must neither fail nor clean up the upload.
			if !isFinalized {
				err = errors.New("webdav upload failed")
			}
		}
		if err != nil {
			qq.setUploadError(err)
			qq.cleanupFailedUpload()
		}
		qq.done <- err
	}()

	result, err := qq.uploadPreparedFile()
	if err == nil && qq.requestCtx.contentLength > 0 && result.FileSize != qq.requestCtx.contentLength {
		err = webDAVStatusError{status: http.StatusBadRequest, msg: "The upload is incomplete."}
	}
	isRepeated := false
	if err == nil {
		isRepeated, err = qq.finalize(result)
	}
	if err != nil {
		return
	}
	isFinalized = true
	if isRepeated {
		qq.removeUpload(qq.requestCtx)
		return
	}
	qq.refineMimeType()
}

func (qq *webDAVUploadFile) setUploadError(err error) {
	if err == nil {
		return
	}
	if qq.requestCtx != nil && qq.requestCtx.op != nil {
		qq.requestCtx.op.err = err
	}
	if closeErr := qq.pipeReader.CloseWithError(err); closeErr != nil && !errors.Is(closeErr, io.ErrClosedPipe) {
		log.Println(closeErr)
	}
}

func (qq *webDAVUploadFile) uploadPreparedFile() (*filesystem.PreparedUploadResult, error) {
	return qq.requestCtx.handler.infra.FileSystem().UploadPreparedFile(
		qq.uploadCtx,
		qq.pipeReader,
		qq.prepared,
	)
}

// finalize turns the upload into an Inbox file. It reports true without creating one if the client
// sent the same file again, for example because it didn't get the response of the first upload.
func (qq *webDAVUploadFile) finalize(result *filesystem.PreparedUploadResult) (bool, error) {
	isRepeated := false
	err := qq.requestCtx.handler.withFinalizationContexts(
		qq.requestCtx,
		qq.requestCtx.credential,
		qq.requestCtx.tenantPublicID,
		qq.requestCtx.spacePublicID,
		qq.resourceID,
		func(spaceCtx *ctxx.SpaceContext) error {
			var err error
			isRepeated, err = qq.isRepeatedUpload(spaceCtx, result)
			if err != nil {
				return err
			}
			if isRepeated {
				return qq.restorePreviousAlias(spaceCtx)
			}

			filename, err := uniqueInboxFilename(
				spaceCtx, qq.prepared.OriginalFilename, qq.prepared.FileID,
			)
			if err != nil {
				return err
			}
			if err := qq.requestCtx.handler.infra.FileSystem().FinalizePreparedUploadAsWithoutMime(
				spaceCtx,
				qq.prepared,
				result,
				filename,
			); err != nil {
				return err
			}
			return spaceCtx.TTx.WebDAVResource.UpdateOneID(qq.resourceID).
				SetState(webdavresourcemodel.Active).
				SetFileID(qq.prepared.FileID).
				SetStoredFileID(qq.prepared.StoredFileID).
				SetFinalizedAt(time.Now()).
				Exec(spaceCtx)
		},
	)
	return isRepeated, err
}

func (qq *webDAVUploadFile) isRepeatedUpload(
	spaceCtx *ctxx.SpaceContext,
	result *filesystem.PreparedUploadResult,
) (bool, error) {
	if qq.nilablePreviousAlias == nil || qq.nilablePreviousAlias.FileID == nil {
		return false, nil
	}
	return spaceCtx.TTx.File.Query().
		Where(
			file.ID(*qq.nilablePreviousAlias.FileID),
			file.SpaceID(spaceCtx.Space.ID),
			file.IsInInbox(true),
			file.DeletedAtIsNil(),
			file.HasVersionsWith(storedfile.ContentSha256(result.ContentSHA256)),
		).
		Exist(spaceCtx)
}

// restorePreviousAlias gives the path back to the file that already has the content, and hands
// the reservation of the repeated upload over to cleanup.
func (qq *webDAVUploadFile) restorePreviousAlias(spaceCtx *ctxx.SpaceContext) error {
	if err := spaceCtx.TTx.WebDAVResource.UpdateOneID(qq.resourceID).
		SetState(webdavresourcemodel.CleanupPending).
		Exec(spaceCtx); err != nil {
		return err
	}
	return createAliasAgain(spaceCtx, spaceCtx.TTx, qq.nilablePreviousAlias)
}

// refineMimeType runs after the finalization commit; like the browser and MCP ingestion, a
// failure leaves the upload successful.
func (qq *webDAVUploadFile) refineMimeType() {
	if _, err := qq.requestCtx.handler.infra.FileSystem().UpdateMimeTypeAfterFinalization(
		qq.uploadCtx,
		true,
		qq.prepared.StoredFileID,
	); err != nil {
		log.Println(err)
	}
}

func (qq *webDAVUploadFile) cleanupFailedUpload() {
	if qq.requestCtx == nil || qq.requestCtx.handler == nil || qq.prepared == nil {
		return
	}
	// A client that breaks off cancels the request context, which must not stop the cleanup.
	ctx, cancel := context.WithTimeout(
		context.WithoutCancel(qq.requestCtx),
		webDAVCleanupTimeout,
	)
	defer cancel()
	// Mark the reservation before removing bytes. A failed finalization commit may still have
	// committed; the reservation is then finalized, cannot be marked, and its temporary object is
	// the only copy of the file. A marked reservation is retried by the scheduler.
	marked, err := qq.requestCtx.handler.markWebDAVUploadCleanupPending(
		ctx,
		qq.requestCtx.credential,
		qq.requestCtx.spacePublicID,
		qq.resourceID,
		qq.prepared.StoredFileID,
		qq.nilablePreviousAlias,
	)
	if err != nil {
		log.Println(err)
		return
	}
	if !marked {
		return
	}
	qq.removeUpload(ctx)
}

// removeUpload removes the bytes and the hidden state of an upload that is marked for cleanup. The
// scheduler retries what fails.
func (qq *webDAVUploadFile) removeUpload(ctx context.Context) {
	if err := qq.requestCtx.handler.infra.FileSystem().RemoveTemporaryObject(
		ctx,
		qq.prepared.TemporaryStoragePath,
		qq.prepared.TemporaryStorageFilename,
	); err != nil {
		log.Println(err)
		return
	}

	if err := qq.requestCtx.handler.cleanupFailedWebDAVUpload(
		ctx,
		qq.requestCtx.credential,
		qq.requestCtx.spacePublicID,
		qq.resourceID,
		qq.prepared.StoredFileID,
	); err != nil {
		log.Println(err)
	}
}

func (qq *webDAVUploadFile) Close() error {
	if qq.closed {
		return nil
	}
	qq.closed = true
	closeErr := qq.pipeWriter.Close()
	uploadErr := <-qq.done
	if closeErr != nil {
		return closeErr
	}
	if uploadErr != nil {
		return uploadErr
	}
	return nil
}

func (qq *webDAVUploadFile) Read([]byte) (int, error)           { return 0, io.EOF }
func (qq *webDAVUploadFile) Readdir(int) ([]os.FileInfo, error) { return nil, os.ErrInvalid }
func (qq *webDAVUploadFile) Seek(int64, int) (int64, error)     { return 0, os.ErrInvalid }
func (qq *webDAVUploadFile) Stat() (os.FileInfo, error) {
	return webDAVFileInfo{name: qq.prepared.OriginalFilename, size: qq.written}, nil
}
func (qq *webDAVUploadFile) Write(p []byte) (int, error) {
	if len(p) > 0 {
		if err := qq.refreshResourceHeartbeat(time.Now()); err != nil {
			qq.setUploadError(err)
			return 0, err
		}
	}
	n, err := qq.pipeWriter.Write(p)
	qq.written += int64(n)
	return n, err
}

func (qq *webDAVUploadFile) refreshResourceHeartbeat(now time.Time) error {
	if !qq.nextBeat.IsZero() && now.Before(qq.nextBeat) {
		return nil
	}
	if qq.requestCtx == nil || qq.requestCtx.handler == nil || qq.requestCtx.credential == nil {
		return errors.New("missing WebDAV upload context")
	}
	tenantDB, ok := qq.requestCtx.handler.tenantDBs.Load(qq.requestCtx.credential.TenantID)
	if !ok {
		return errors.New("tenant db missing")
	}
	heartbeatCtx, cancel := context.WithTimeout(qq.requestCtx, webDAVResourceHeartbeatTimeout)
	defer cancel()
	heartbeatCtx = tenantprivacy.DecisionContext(
		enttenantschema.WithUnfinishedUploads(heartbeatCtx),
		tenantprivacy.Allow,
	)
	touched, err := tenantDB.ReadWriteConn.WebDAVResource.Update().
		Where(
			enttenantwebdavresource.ID(qq.resourceID),
			enttenantwebdavresource.CredentialPublicID(
				entx.NewCIText(qq.requestCtx.credential.PublicID),
			),
			enttenantwebdavresource.StateEQ(webdavresourcemodel.Uploading),
			enttenantwebdavresource.HasSpaceWith(
				space.PublicIDEQ(entx.NewCIText(qq.requestCtx.spacePublicID)),
			),
		).
		SetLastProgressAt(now).
		Save(heartbeatCtx)
	if err != nil {
		return err
	}
	if touched != 1 {
		return webDAVStatusError{status: http.StatusConflict, msg: webDAVUploadInterrupted}
	}
	qq.nextBeat = now.Add(webDAVResourceHeartbeatInterval)
	return nil
}

// uniqueInboxFilename cleans the name and numbers it if a file other than fileID uses it.
func uniqueInboxFilename(
	ctx *ctxx.SpaceContext, desired string, fileID int64,
) (string, error) {
	desired = namex.Clean(desired)
	names, err := ctx.TTx.File.Query().
		Where(
			file.SpaceID(ctx.Space.ID),
			file.IsInInbox(true),
			file.IsDirectory(false),
			file.DeletedAtIsNil(),
			file.IDNEQ(fileID),
		).
		Select(file.FieldName).
		Strings(ctx)
	if err != nil {
		return "", err
	}
	used := make(map[string]struct{}, len(names))
	for _, name := range names {
		used[name] = struct{}{}
	}
	if _, ok := used[desired]; !ok {
		return desired, nil
	}
	for i := 2; ; i++ {
		candidate := numberedFilename(desired, i)
		if _, ok := used[candidate]; !ok {
			return candidate, nil
		}
	}
}

// numberedFilename adds the number before the extension: scan.pdf becomes scan (2).pdf. It shortens
// names that would get too long.
func numberedFilename(filename string, number int) string {
	suffix := " (" + strconv.Itoa(number) + ")"
	ext := filepath.Ext(filename)
	isDotFile := ext == filename
	if isDotFile || len(suffix)+len(ext) >= filenamex.MaxLengthInBytes {
		ext = ""
	}
	suffix += ext
	base := strings.TrimSuffix(filename, ext)
	base = base[:min(len(base), filenamex.MaxLengthInBytes-len(suffix))]
	// removes a character that was cut in half
	return strings.ToValidUTF8(base, "") + suffix
}

var _ webdav.File = (*webDAVUploadFile)(nil)
