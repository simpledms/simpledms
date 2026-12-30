package webdav

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"

	"golang.org/x/net/webdav"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/predicate"
	enttenantwebdavresource "github.com/simpledms/simpledms/db/enttenant/webdavresource"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/filesource"
	credentialmodel "github.com/simpledms/simpledms/model/main/webdavcredential"
	webdavresourcemodel "github.com/simpledms/simpledms/model/tenant/webdavresource"
)

type webDAVRequestContext struct {
	context.Context
	handler        *Handler
	credential     *credentialmodel.AuthRecord
	tenantPublicID string
	spacePublicID  string
	contentLength  int64
	op             *webDAVOperation
	// filesFolderName is the Files folder in the credential owner's account language.
	filesFolderName string
	reader          *webDAVSpaceReader
}

func (qq *webDAVRequestContext) parsePath(name string) (webDAVPath, bool) {
	return parseWebDAVSuffix(name, qq.handler.filesFolderNames)
}

// isVisible reports whether the credential's permissions include pathx in its namespace.
func (qq *webDAVRequestContext) isVisible(pathx webDAVPath) bool {
	return isWebDAVPathVisible(pathx, qq.credential.Permissions)
}

func (qq *webDAVRequestContext) directory(pathx webDAVPath) *webDAVDirectory {
	permissions := qq.credential.Permissions
	switch {
	case pathx.isRoot:
		return &webDAVDirectory{
			info: webDAVFileInfo{name: "/", isDir: true},
			list: func() ([]os.FileInfo, error) {
				var entries []os.FileInfo
				if permissions.HasInbox() {
					entries = append(entries, webDAVFileInfo{name: webDAVInbox, isDir: true})
				}
				if permissions.CanReadFiles {
					entries = append(entries, webDAVFileInfo{name: qq.filesFolderName, isDir: true})
				}
				return entries, nil
			},
		}
	case pathx.isInbox:
		return &webDAVDirectory{
			info: webDAVFileInfo{name: webDAVInbox, isDir: true},
			list: func() ([]os.FileInfo, error) {
				if !permissions.CanReadInbox {
					return nil, nil
				}
				return qq.reader.children(pathx)
			},
		}
	}
	name := qq.filesFolderName
	if len(pathx.segments) > 0 {
		name = pathx.filename
	}
	return &webDAVDirectory{
		info: webDAVFileInfo{name: name, isDir: true},
		list: func() ([]os.FileInfo, error) {
			return qq.reader.children(pathx)
		},
	}
}

func (qq *webDAVRequestContext) openUploadFile(pathx webDAVPath) (webdav.File, error) {
	reservation, err := qq.reserveUpload(pathx)
	if err != nil {
		qq.op.err = err
		return nil, err
	}
	pipeReader, pipeWriter := io.Pipe()
	uploadFile := &webDAVUploadFile{
		requestCtx:           qq,
		resourceID:           reservation.resourceID,
		prepared:             reservation.prepared,
		uploadCtx:            reservation.uploadCtx,
		nilablePreviousAlias: reservation.nilablePreviousAlias,
		pipeReader:           pipeReader,
		pipeWriter:           pipeWriter,
		done:                 make(chan error, 1),
	}
	go uploadFile.upload()
	return uploadFile, nil
}

func (qq *webDAVRequestContext) reserveUpload(pathx webDAVPath) (*webDAVReservation, error) {
	tenantTx, spaceCtx, err := qq.tenantWriteSpaceContext()
	if err != nil {
		return nil, err
	}
	committed := false
	defer rollbackTenantTx(tenantTx, &committed)

	previousAlias, err := qq.releaseAlias(spaceCtx, pathx)
	if err != nil {
		return nil, err
	}

	isUploading, err := qq.isUploading(spaceCtx, pathx)
	if err != nil {
		return nil, err
	}
	if isUploading {
		return nil, webDAVStatusError{status: http.StatusConflict, msg: webDAVUploadRunning}
	}

	resourcex, err := spaceCtx.TTx.WebDAVResource.Create().
		SetCredentialPublicID(entx.NewCIText(qq.credential.PublicID)).
		SetSpaceID(spaceCtx.Space.ID).
		SetDavPath(pathx.canonical).
		Save(spaceCtx)
	if err != nil {
		return nil, webDAVStatusError{status: http.StatusConflict, msg: webDAVUploadRunning}
	}
	prepared, err := qq.handler.infra.FileSystem().PrepareFileUploadIntentWithSource(
		spaceCtx,
		pathx.filename,
		spaceCtx.SpaceRootDir().ID,
		true,
		filesource.WebDAV,
	)
	if err != nil {
		return nil, err
	}
	resourcex, err = resourcex.Update().SetStoredFileID(prepared.StoredFileID).Save(spaceCtx)
	if err != nil {
		return nil, err
	}
	if err := tenantTx.Commit(); err != nil {
		return nil, err
	}
	committed = true
	return &webDAVReservation{
		resourceID:           resourcex.ID,
		prepared:             prepared,
		uploadCtx:            uploadPhaseContext(spaceCtx),
		nilablePreviousAlias: previousAlias,
	}, nil
}

// releaseAlias frees a path for the next file with the same name, since devices reuse names. The
// file that had the path keeps its name and can no longer be renamed with MOVE. The released alias
// is nil if the path was free.
func (qq *webDAVRequestContext) releaseAlias(
	spaceCtx *ctxx.SpaceContext,
	pathx webDAVPath,
) (*enttenant.WebDAVResource, error) {
	alias, err := spaceCtx.TTx.WebDAVResource.Query().
		Where(append(
			qq.aliasScope(spaceCtx, pathx),
			enttenantwebdavresource.StateEQ(webdavresourcemodel.Active),
		)...).
		Only(spaceCtx)
	if err != nil {
		if enttenant.IsNotFound(err) {
			var nilableAlias *enttenant.WebDAVResource
			return nilableAlias, nil
		}
		return nil, err
	}
	if err := spaceCtx.TTx.WebDAVResource.DeleteOne(alias).Exec(spaceCtx); err != nil {
		return nil, err
	}
	return alias, nil
}

// createAliasAgain gives a path back to the file that lost it with releaseAlias.
func createAliasAgain(
	ctx context.Context,
	tenantTx *enttenant.Tx,
	alias *enttenant.WebDAVResource,
) error {
	return tenantTx.WebDAVResource.Create().
		SetCredentialPublicID(alias.CredentialPublicID).
		SetSpaceID(alias.SpaceID).
		SetDavPath(alias.DavPath).
		SetState(webdavresourcemodel.Active).
		SetNillableFileID(alias.FileID).
		SetNillableStoredFileID(alias.StoredFileID).
		SetNillableFinalizedAt(alias.FinalizedAt).
		Exec(ctx)
}

func (qq *webDAVRequestContext) isUploading(
	spaceCtx *ctxx.SpaceContext,
	pathx webDAVPath,
) (bool, error) {
	return spaceCtx.TTx.WebDAVResource.Query().
		Where(append(
			qq.aliasScope(spaceCtx, pathx),
			enttenantwebdavresource.StateEQ(webdavresourcemodel.Uploading),
		)...).
		Exist(spaceCtx)
}

func (qq *webDAVRequestContext) aliasScope(
	spaceCtx *ctxx.SpaceContext,
	pathx webDAVPath,
) []predicate.WebDAVResource {
	return []predicate.WebDAVResource{
		enttenantwebdavresource.CredentialPublicID(entx.NewCIText(qq.credential.PublicID)),
		enttenantwebdavresource.SpaceID(spaceCtx.Space.ID),
		enttenantwebdavresource.DavPath(pathx.canonical),
	}
}

// uploadPhaseContext returns the reservation's identity for streaming and finalization
// preparation after both of its transactions have committed. Both report read-only, so
// transaction helpers open fresh transactions from the DB handles instead of reusing the
// closed ones.
func uploadPhaseContext(reservationCtx *ctxx.SpaceContext) *ctxx.SpaceContext {
	tenantCtx := ctxx.NewTenantContextWithUser(
		reservationCtx.MainCtx(),
		reservationCtx.TTx,
		reservationCtx.TenantCtx().Tenant,
		reservationCtx.TenantCtx().User,
		true,
	)
	return ctxx.NewSpaceContext(tenantCtx, reservationCtx.Space)
}

func (qq *webDAVRequestContext) renameActiveResource(oldPath webDAVPath, newPath webDAVPath) error {
	tenantTx, spaceCtx, err := qq.tenantWriteSpaceContext()
	if err != nil {
		return err
	}
	committed := false
	defer rollbackTenantTx(tenantTx, &committed)

	isUploading, err := qq.isUploading(spaceCtx, newPath)
	if err != nil {
		return err
	}
	if isUploading {
		return webDAVStatusError{status: http.StatusConflict, msg: webDAVUploadRunning}
	}

	resourcex, err := tenantTx.WebDAVResource.Query().
		Where(append(
			qq.aliasScope(spaceCtx, oldPath),
			enttenantwebdavresource.StateEQ(webdavresourcemodel.Active),
		)...).
		Only(spaceCtx)
	if err != nil {
		if enttenant.IsNotFound(err) {
			return webDAVStatusError{status: http.StatusConflict, msg: webDAVRenameRefused}
		}
		return err
	}
	if resourcex.FileID == nil {
		committed = releaseInactiveAlias(spaceCtx, tenantTx, resourcex.ID)
		return webDAVStatusError{status: http.StatusConflict, msg: webDAVRenameRefused}
	}
	filex, err := tenantTx.File.Query().
		Where(
			file.ID(*resourcex.FileID),
			file.SpaceID(spaceCtx.Space.ID),
			file.IsDirectory(false),
			file.IsInInbox(true),
		).
		Only(spaceCtx)
	if err != nil {
		if enttenant.IsNotFound(err) {
			committed = releaseInactiveAlias(spaceCtx, tenantTx, resourcex.ID)
			return webDAVStatusError{status: http.StatusConflict, msg: webDAVRenameRefused}
		}
		return err
	}
	if newPath.canonical != oldPath.canonical {
		if _, err := qq.releaseAlias(spaceCtx, newPath); err != nil {
			return err
		}
	}
	filename, err := uniqueInboxFilename(spaceCtx, newPath.filename, filex.ID)
	if err != nil {
		return err
	}
	if _, err := filex.Update().SetName(filename).Save(spaceCtx); err != nil {
		return err
	}
	if _, err := resourcex.Update().SetDavPath(newPath.canonical).Save(spaceCtx); err != nil {
		return err
	}
	if err := tenantTx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

// releaseInactiveAlias deletes an alias whose file can no longer be renamed and reports whether
// the transaction committed. The MOVE is rejected either way; after a failure the alias stays
// until a later MOVE releases it, or a PUT to its path if the file is gone or left the Inbox.
func releaseInactiveAlias(
	spaceCtx *ctxx.SpaceContext,
	tenantTx *enttenant.Tx,
	resourceID int64,
) bool {
	if err := tenantTx.WebDAVResource.DeleteOneID(resourceID).Exec(spaceCtx); err != nil {
		log.Println(err)
		return false
	}
	if err := tenantTx.Commit(); err != nil {
		log.Println(err)
		return false
	}
	return true
}

func (qq *webDAVRequestContext) tenantWriteSpaceContext() (*enttenant.Tx, *ctxx.SpaceContext, error) {
	mainTx, err := qq.handler.mainDB.Tx(qq, true)
	if err != nil {
		return nil, nil, err
	}
	committedMain := false
	defer rollbackMainTx(mainTx, &committedMain)
	spaceCtx, tenantTx, err := qq.handler.webDAVSpaceContext(
		qq,
		mainTx,
		true,
		qq.credential,
		qq.tenantPublicID,
		qq.spacePublicID,
		false,
		nil,
	)
	if err != nil {
		return nil, nil, err
	}
	if err := mainTx.Commit(); err != nil {
		_ = tenantTx.Rollback()
		return nil, nil, err
	}
	committedMain = true
	return tenantTx, spaceCtx, nil
}
