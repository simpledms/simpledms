package filesystem

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"filippo.io/age"
	securejoin "github.com/cyphar/filepath-securejoin"
	"github.com/minio/minio-go/v7"

	"github.com/simpledms/simpledms/common/txx"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	entmainschema "github.com/simpledms/simpledms/db/entmain/schema"
	"github.com/simpledms/simpledms/db/entmain/systemconfig"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/storedfile"
	"github.com/simpledms/simpledms/encryptor"
	"github.com/simpledms/simpledms/model/main/common/filesource"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/pathx"
	"github.com/simpledms/simpledms/util"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/filenamex"
	"github.com/simpledms/simpledms/util/fileutil"
	"github.com/simpledms/simpledms/util/recoverx"
)

type S3FileSystem struct {
	*FileSystem
	client                *minio.Client
	bucketName            string
	disableFileEncryption bool
	storageQuota          *StorageQuota
}

const bytesPerMiB int64 = 1024 * 1024

const uploadProgressInterval = 30 * time.Second

const (
	emptyUploadMessage            = "Upload is empty."
	couldNotSaveFileMessage       = "Could not save file."
	tenantDatabaseNotFoundMessage = "Organization database not found."
)

var errUploadTooLarge = errors.New("upload is too large")
var errStoredObjectMismatch = errors.New("stored object mismatch")
var errMissingFileIdentity = errors.New("file encryption identity is not available")

func NewS3FileSystem(
	client *minio.Client,
	bucketName string,
	fileSystem *FileSystem,
	disableFileEncryption bool,
	storageQuota *StorageQuota,
) *S3FileSystem {
	if storageQuota == nil {
		storageQuota = NewStorageQuota(false)
	}

	return &S3FileSystem{
		FileSystem:            fileSystem,
		client:                client,
		bucketName:            bucketName,
		disableFileEncryption: disableFileEncryption,
		storageQuota:          storageQuota,
	}
}

func (qq *S3FileSystem) AccountFileConversion() *AccountFileConversion {
	return NewAccountFileConversion(qq)
}

func (qq *S3FileSystem) PermanentFileDeletion() *PermanentFileDeletion {
	return NewPermanentFileDeletion(qq)
}

func (qq *S3FileSystem) TenantUsageBytes(ctx ctxx.Context) (int64, int64, error) {
	return qq.storageQuota.TenantUsageBytes(ctx)
}

func (qq *S3FileSystem) StorageQuota() *StorageQuota {
	return qq.storageQuota
}

func (qq *S3FileSystem) IsFileEncryptionDisabled() bool {
	return qq.disableFileEncryption
}

// BucketName returns the bucket used for file storage.
func (qq *S3FileSystem) BucketName() string {
	return qq.bucketName
}

// caller has to close io.ReadCloser
// TODO OpenFile or CopyFile?
func (qq *S3FileSystem) OpenFile(ctx ctxx.Context, file *storedfilemodel.StoredFile) (io.ReadCloser, error) {
	objectName, err := file.ObjectNameWithPrefix()
	if err != nil {
		log.Println(err)
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not get object name.")
	}

	x25519Identity, err := qq.x25519Identity(ctx, objectName)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return qq.UnsafeOpenFile(ctx, x25519Identity, file)
}

// caller has to close io.ReadCloser;
//
// Unsafe because it should never be used directly, but is done in Scheduler because otherwise
// ctxx.TenantContext needs to be constructed
func (qq *S3FileSystem) UnsafeOpenFile(ctx context.Context, x25519Identity *age.X25519Identity, file *storedfilemodel.StoredFile) (io.ReadCloser, error) {
	if !qq.disableFileEncryption && x25519Identity == nil {
		return nil, errMissingFileIdentity
	}
	objectName, err := file.ObjectNameWithPrefix()
	if err != nil {
		log.Println(err)
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not get object name.")
	}

	obj, err := qq.client.GetObject(ctx, qq.bucketName, objectName, minio.GetObjectOptions{
		ServerSideEncryption: nil,
		VersionID:            "",
		PartNumber:           0,
		Checksum:             false,
		Internal:             minio.AdvancedGetOptions{},
	})
	if err != nil {
		// if the file doesn't exist an error might not be returned, just the client starts reading the file...
		log.Println(err)
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not open file.")
	}

	// caller has to close pipeReader
	pipeReader, pipeWriter := io.Pipe()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				recoverx.LogPanic("open file", r)
				_ = pipeWriter.CloseWithError(errors.New("could not read stored file"))
			}
		}()
		var err error

		// FIXME when to close obj?
		defer func() {
			err = obj.Close()
			if err != nil {
				log.Println(err)
			}
		}()

		// A missing S3 object can first surface as an age header read error.
		gzipReader, err := qq.openStoredContent(obj, x25519Identity)
		if err != nil {
			log.Println(err)

			erry := pipeWriter.CloseWithError(err)
			if erry != nil {
				log.Println(erry)
			}
			return
		}
		defer func() {
			// FIXME is order important as for write?
			err = gzipReader.Close()
			if err != nil {
				log.Println(err)
			}
		}()

		if _, err := io.Copy(pipeWriter, gzipReader); err != nil {
			erry := pipeWriter.CloseWithError(err)
			if erry != nil {
				log.Println(erry)
			}
			return
		}

		err = pipeWriter.Close()
		if err != nil {
			log.Println(err)
		}
	}()

	return pipeReader, nil
}

// UnsafeObjectSizes returns the size of each object below prefix, keyed by object name. Lists up to
// 1000 objects per request instead of a request per object, so that large tenants can be checked
// quickly.
//
// Unsafe because it is not bound to a ctxx.TenantContext, see UnsafeOpenFile.
func (qq *S3FileSystem) UnsafeObjectSizes(ctx context.Context, prefix string) (map[string]int64, error) {
	// stops the listing goroutine of minio when returning before the listing is drained
	listCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sizesByObjectName := map[string]int64{}
	listOptions := minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: true,
	}
	for object := range qq.client.ListObjects(listCtx, qq.bucketName, listOptions) {
		if object.Err != nil {
			log.Println(object.Err)
			return nil, object.Err
		}
		sizesByObjectName[object.Key] = object.Size
	}

	return sizesByObjectName, nil
}

// UnsafeVerifyStoredObject reads one object into a local snapshot while verifying its entire
// decoded content. The caller must compare its hashes with the trusted record and close it.
// Unsafe because the caller supplies the object name and identity without a TenantContext.
func (qq *S3FileSystem) UnsafeVerifyStoredObject(
	ctx context.Context,
	identity *age.X25519Identity,
	objectName string,
) (*VerifiedStoredObject, error) {
	localFile, err := os.CreateTemp("", "simpledms-verified-object-*")
	if err != nil {
		log.Println(err)
		return nil, err
	}
	verified := newVerifiedStoredObject(localFile)
	isVerified := false
	defer func() {
		if !isVerified {
			if err := verified.Close(); err != nil {
				log.Println(err)
			}
		}
	}()

	object, err := qq.client.GetObject(ctx, qq.bucketName, objectName, minio.GetObjectOptions{})
	if err != nil {
		log.Println(err)
		return nil, err
	}
	storage := &hashingWriter{
		w:      localFile,
		sha256: sha256.New(),
		crc32c: crc32.New(crc32.MakeTable(crc32.Castagnoli)),
	}
	contentSize, contentSHA256, readErr := qq.verifyStoredContent(
		io.TeeReader(object, storage), identity,
	)
	err = errors.Join(readErr, object.Close())
	if err != nil {
		log.Println(err)
		return nil, err
	}
	verified.result = savedFileResult{
		fileSize:      contentSize,
		contentSHA256: contentSHA256,
		storageSize:   storage.count,
		storageSHA256: hex.EncodeToString(storage.sha256.Sum(nil)),
		storageCRC32C: base64.StdEncoding.EncodeToString(storage.crc32c.Sum(nil)),
	}
	isVerified = true
	return verified, nil
}

func (qq *S3FileSystem) openStoredContent(
	stored io.Reader,
	identity *age.X25519Identity,
) (*gzip.Reader, error) {
	compressed := stored
	if !qq.disableFileEncryption {
		if identity == nil {
			return nil, errMissingFileIdentity
		}
		var err error
		compressed, err = age.Decrypt(stored, identity)
		if err != nil {
			return nil, err
		}
	}
	return gzip.NewReader(compressed)
}

func (qq *S3FileSystem) verifyStoredContent(
	stored io.Reader,
	identity *age.X25519Identity,
) (int64, string, error) {
	content, err := qq.openStoredContent(stored, identity)
	if err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	size, readErr := io.Copy(hasher, content)
	if err := errors.Join(readErr, content.Close()); err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}

// UnsafeRecoverVerifiedTenantObject uploads a verified snapshot to a fresh tenant object and
// returns its storage filename. It does not update the database or remove any storage objects.
// Unsafe because the caller must authorize the tenant and verify the snapshot against its record.
func (qq *S3FileSystem) UnsafeRecoverVerifiedTenantObject(
	ctx context.Context,
	tenantID string,
	originalFilename string,
	verified *VerifiedStoredObject,
) (string, error) {
	if !filenamex.IsAllowed(tenantID) || tenantID == "." ||
		!filenamex.IsAllowed(originalFilename) || originalFilename == "." ||
		verified == nil || verified.file == nil {
		return "", e.NewHTTPErrorf(http.StatusConflict, "Invalid file recovery location.")
	}
	if _, err := verified.file.Seek(0, io.SeekStart); err != nil {
		log.Println(err)
		return "", err
	}
	storageFilename := qq.storageFilename(originalFilename, util.NewPublicID())
	objectName := filepath.Join(pathx.S3StoragePrefix(tenantID), storageFilename)
	options := minio.PutObjectOptions{
		NumThreads: 2,
		PartSize:   8 * 1024 * 1024,
	}
	options.SetMatchETagExcept("*")
	_, err := qq.client.PutObject(
		ctx, qq.bucketName, objectName, verified.file, verified.StorageSize(), options,
	)
	if err != nil {
		log.Println(err)
		return "", err
	}
	if err := qq.verifyObject(
		ctx, objectName, verified.StorageSize(), verified.StorageSHA256(),
	); err != nil {
		log.Println(err)
		return "", err
	}
	return storageFilename, nil
}

// saveFile appends the original extension. Check that it will write to the
// recorded object before restoring a backup or moving an account upload.
func storageFilenameStem(originalFilename, storageFilename string) (string, error) {
	stem, ok := strings.CutSuffix(storageFilename, filepath.Ext(originalFilename)+".gz.age")
	if !ok || stem == "" || !filenamex.IsAllowed(storageFilename) {
		return "", e.NewHTTPErrorf(http.StatusBadRequest, "Invalid storage filename.")
	}
	return stem, nil
}

// used for restore of backup
func (qq *S3FileSystem) UnsafeUploadBlobToStorageLocation(
	ctx context.Context,
	x25519Identity *age.X25519Identity,
	fileToSave io.Reader,
	originalFilename string,
	storagePath string,
	storageFilename string,
) error {
	storageFilenameWithoutExt, err := storageFilenameStem(originalFilename, storageFilename)
	if err != nil {
		return err
	}
	_, _, _, err = qq.saveFile(
		ctx,
		x25519Identity,
		fileToSave,
		originalFilename,
		storageFilenameWithoutExt,
		storagePath,
		nil,
	)

	return err
}

func (qq *S3FileSystem) PrepareFileUploadWithSource(
	ctx ctxx.Context,
	originalFilename string,
	parentDirFileID int64,
	isInInbox bool,
	source filesource.FileSource,
) (*PreparedUpload, error) {
	return qq.prepareFileUploadWithSource(ctx, originalFilename, parentDirFileID, isInInbox, source, true)
}

func (qq *S3FileSystem) PrepareFileUploadIntentWithSource(
	ctx ctxx.Context,
	originalFilename string,
	parentDirFileID int64,
	isInInbox bool,
	source filesource.FileSource,
) (*PreparedUpload, error) {
	return qq.prepareFileUploadWithSource(
		ctx,
		originalFilename,
		parentDirFileID,
		isInInbox,
		source,
		false,
	)
}

func (qq *S3FileSystem) prepareFileUploadWithSource(
	ctx ctxx.Context,
	originalFilename string,
	parentDirFileID int64,
	isInInbox bool,
	source filesource.FileSource,
	checkExisting bool,
) (*PreparedUpload, error) {
	meta, err := qq.prepareUploadMetadata(ctx, originalFilename)
	if err != nil {
		return nil, err
	}
	if checkExisting {
		err := qq.ensureFilenameIsAvailable(ctx, meta.originalFilename, parentDirFileID, isInInbox)
		if err != nil {
			return nil, err
		}
	}
	prepared, err := qq.createStoredFileForPreparedUpload(ctx, meta)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	prepared.IsNewFile = true
	prepared.ParentDirFileID = parentDirFileID
	prepared.IsInInbox = isInInbox
	prepared.Source = source

	return prepared, nil
}

func (qq *S3FileSystem) PrepareFileVersionUpload(
	ctx ctxx.Context,
	originalFilename string,
	fileID int64,
) (*PreparedUpload, error) {
	meta, err := qq.prepareUploadMetadata(ctx, originalFilename)
	if err != nil {
		return nil, err
	}

	filex, err := ctx.TenantCtx().TTx.File.Get(ctx, fileID)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	if filex.IsDirectory {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Cannot upload versions for folders.")
	}
	// a new version may keep the name of the file it replaces
	if meta.originalFilename != filex.Name {
		err = qq.ensureFilenameIsAvailable(ctx, meta.originalFilename, filex.ParentID, filex.IsInInbox)
		if err != nil {
			return nil, err
		}
	}

	prepared, err := qq.createStoredFileForPreparedUpload(ctx, meta)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	prepared.FileID = filex.ID
	prepared.ParentDirFileID = filex.ParentID
	prepared.IsInInbox = filex.IsInInbox

	return prepared, nil
}

func (qq *S3FileSystem) prepareUploadMetadata(ctx ctxx.Context, originalFilename string) (*uploadMetadata, error) {
	if filepath.Clean(originalFilename) != originalFilename || !filenamex.IsAllowed(originalFilename) {
		log.Println("invalid filename")
		return nil, NewFilenameError(originalFilename)
	}

	tmpStoragePrefix := pathx.S3TemporaryStoragePrefix(ctx.TenantCtx().TenantID)
	if tmpStoragePrefix == "" {
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Storage path is empty.")
	}

	storageFilenameWithoutExt := util.NewPublicID()
	storageFilename := qq.storageFilename(originalFilename, storageFilenameWithoutExt)

	return &uploadMetadata{
		originalFilename:          originalFilename,
		temporaryStoragePath:      tmpStoragePrefix,
		storageFilenameWithoutExt: storageFilenameWithoutExt,
		storageFilename:           storageFilename,
	}, nil
}

// HandlePreparedUploadFailure marks an unfinished upload and optionally removes its temporary
// object.
func (qq *S3FileSystem) HandlePreparedUploadFailure(
	ctx *ctxx.SpaceContext,
	prepared *PreparedUpload,
	cause error,
	cleanup bool,
) {
	if cause != nil {
		log.Println(cause)
	}
	if prepared == nil {
		return
	}
	if cleanup {
		if err := qq.RemoveTemporaryObject(
			ctx, prepared.TemporaryStoragePath, prepared.TemporaryStorageFilename,
		); err != nil {
			log.Println(err)
		}
	}
	_, err := txx.WithTenantWriteSpaceTx(
		ctx,
		func(writeCtx *ctxx.SpaceContext) (*struct{}, error) {
			ctxWithIncomplete := tenantprivacy.DecisionContext(
				enttenantschema.WithUnfinishedUploads(writeCtx), tenantprivacy.Allow,
			)
			return nil, writeCtx.TTx.StoredFile.UpdateOneID(prepared.StoredFileID).
				SetUploadFailedAt(time.Now()).Exec(ctxWithIncomplete)
		},
	)
	if err != nil {
		log.Println(err)
	}
}

// HandlePreparedAccountUploadFailure marks an unfinished temporary account upload and optionally
// removes its temporary object.
func (qq *S3FileSystem) HandlePreparedAccountUploadFailure(
	ctx ctxx.Context,
	prepared *PreparedAccountUpload,
	cause error,
	cleanup bool,
) {
	if cause != nil {
		log.Println(cause)
	}
	if prepared == nil {
		return
	}
	if cleanup {
		if err := qq.RemoveTemporaryObject(
			ctx, prepared.StoragePath, prepared.StorageFilename,
		); err != nil {
			log.Println(err)
		}
	}
	_, err := txx.WithMainWriteTx(ctx, func(writeTx *entmain.Tx) (*struct{}, error) {
		ctxWithIncomplete := entmainschema.WithUnfinishedUploads(ctx)
		return nil, writeTx.TemporaryFile.
			UpdateOneID(prepared.TemporaryFileID).
			SetUploadFailedAt(time.Now()).
			Exec(ctxWithIncomplete)
	})
	if err != nil {
		log.Println(err)
	}
}

func (qq *S3FileSystem) createStoredFileForPreparedUpload(
	ctx ctxx.Context,
	meta *uploadMetadata,
) (*PreparedUpload, error) {
	finalStoragePrefix := pathx.S3StoragePrefix(ctx.TenantCtx().TenantID)
	now := time.Now()
	storedFilex, err := ctx.TenantCtx().TTx.StoredFile.Create().
		SetFilename(meta.originalFilename).
		SetSizeInStorage(0).
		SetStorageType(storagetype.S3).
		SetBucketName(qq.bucketName).
		SetStoragePath(finalStoragePrefix).
		SetStorageFilename(meta.storageFilename).
		// temporary because it gets moved by scheduler to prevent orphan files in object storage
		// if transaction fails
		SetTemporaryStoragePath(meta.temporaryStoragePath).
		SetTemporaryStorageFilename(meta.storageFilename).
		SetUploadStartedAt(now).
		SetUploadLastProgressAt(now).
		Save(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	prepared := &PreparedUpload{
		StoredFileID:              storedFilex.ID,
		OriginalFilename:          meta.originalFilename,
		StorageFilenameWithoutExt: meta.storageFilenameWithoutExt,
		StorageFilename:           meta.storageFilename,
		TemporaryStoragePath:      meta.temporaryStoragePath,
		TemporaryStorageFilename:  meta.storageFilename,
	}

	return prepared, nil
}

func (qq *S3FileSystem) ensureFilenameIsAvailable(
	ctx ctxx.Context,
	filename string,
	parentDirFileID int64,
	isInInbox bool,
) error {
	// A name is unique per folder. Spaces without folder mode keep all files in the root folder and
	// allow repeated names only in the Inbox.
	if isInInbox && !ctx.SpaceCtx().Space.IsFolderMode {
		return nil
	}

	fileExists := ctx.SpaceCtx().Space.QueryFiles().
		Where(file.Name(filename), file.ParentID(parentDirFileID), file.IsInInbox(isInInbox)).
		ExistX(ctx)
	if fileExists {
		return newNameTakenError(filename)
	}

	return nil
}

// caller has to close fileToSave
func (qq *S3FileSystem) UploadPreparedFileWithExpectedSize(
	ctx ctxx.Context,
	fileToSave io.Reader,
	prepared *PreparedUpload,
	expectedUploadedBytes int64,
) (*PreparedUploadResult, error) {
	if expectedUploadedBytes <= 0 {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, emptyUploadMessage)
	}

	nilableUploadLimitBytes, err := qq.NilableEffectiveUploadSizeLimitBytes(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	if nilableUploadLimitBytes != nil && expectedUploadedBytes > *nilableUploadLimitBytes {
		return nil, qq.uploadTooLargeError(*nilableUploadLimitBytes)
	}

	limitedFileToSave := fileToSave
	if nilableUploadLimitBytes != nil {
		limitedFileToSave = &maxBytesReader{r: fileToSave, max: *nilableUploadLimitBytes}
	}
	mimeReader := &mimeSniffingReader{r: limitedFileToSave}

	if expectedUploadedBytes > 0 && ctx.IsTenantCtx() {
		err := qq.EnsureTenantStorageLimit(ctx, expectedUploadedBytes)
		if err != nil {
			return nil, err
		}
	}

	fileInfo, fileSize, contentSHA256, storageCRC32C, err := qq.uploadPreparedFileWithParams(
		ctx,
		mimeReader,
		prepared.OriginalFilename,
		prepared.StorageFilenameWithoutExt,
		prepared.TemporaryStoragePath,
		prepared.StorageFilename,
		qq.storedFileUploadHeartbeat(ctx, prepared.StoredFileID),
	)
	if err != nil {
		if errors.Is(err, errUploadTooLarge) && nilableUploadLimitBytes != nil {
			return nil, qq.uploadTooLargeError(*nilableUploadLimitBytes)
		}
		log.Println(err)
		return nil, err
	}
	if fileSize != expectedUploadedBytes {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Upload size mismatch.")
	}
	if fileSize == 0 {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, emptyUploadMessage)
	}

	if nilableUploadLimitBytes != nil && fileSize > *nilableUploadLimitBytes {
		return nil, qq.uploadTooLargeError(*nilableUploadLimitBytes)
	}

	return &PreparedUploadResult{
		FileInfo:      fileInfo,
		FileSize:      fileSize,
		ContentSHA256: contentSHA256,
		StorageCRC32C: storageCRC32C,
		MimeType:      mimeReader.MimeType(),
	}, nil
}

func (qq *S3FileSystem) UploadPreparedFile(
	ctx ctxx.Context,
	fileToSave io.Reader,
	prepared *PreparedUpload,
) (*PreparedUploadResult, error) {
	nilableUploadLimitBytes, err := qq.NilableEffectiveUploadSizeLimitBytes(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	limitedFileToSave := fileToSave
	if nilableUploadLimitBytes != nil {
		limitedFileToSave = &maxBytesReader{r: fileToSave, max: *nilableUploadLimitBytes}
	}
	mimeReader := &mimeSniffingReader{r: limitedFileToSave}

	fileInfo, fileSize, contentSHA256, storageCRC32C, err := qq.uploadPreparedFileWithParams(
		ctx,
		mimeReader,
		prepared.OriginalFilename,
		prepared.StorageFilenameWithoutExt,
		prepared.TemporaryStoragePath,
		prepared.StorageFilename,
		qq.storedFileUploadHeartbeat(ctx, prepared.StoredFileID),
	)
	if err != nil {
		if errors.Is(err, errUploadTooLarge) && nilableUploadLimitBytes != nil {
			return nil, qq.uploadTooLargeError(*nilableUploadLimitBytes)
		}
		log.Println(err)
		return nil, err
	}
	if fileSize == 0 {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, emptyUploadMessage)
	}

	return &PreparedUploadResult{
		FileInfo:      fileInfo,
		FileSize:      fileSize,
		ContentSHA256: contentSHA256,
		StorageCRC32C: storageCRC32C,
		MimeType:      mimeReader.MimeType(),
	}, nil
}

func (qq *S3FileSystem) FinalizePreparedUploadAsWithoutMime(
	ctx ctxx.Context,
	prepared *PreparedUpload,
	result *PreparedUploadResult,
	filename string,
) error {
	return qq.finalizePreparedUploadAs(ctx, prepared, result, filename)
}

func (qq *S3FileSystem) FinalizePreparedUploadWithoutMime(
	ctx ctxx.Context,
	prepared *PreparedUpload,
	result *PreparedUploadResult,
) error {
	return qq.finalizePreparedUploadAs(ctx, prepared, result, prepared.OriginalFilename)
}

func (qq *S3FileSystem) finalizePreparedUploadAs(
	ctx ctxx.Context,
	prepared *PreparedUpload,
	result *PreparedUploadResult,
	filename string,
) error {
	err := qq.EnsureTenantStorageLimit(ctx, result.FileSize)
	if err != nil {
		return err
	}

	ctxWithIncomplete := tenantprivacy.DecisionContext(
		enttenantschema.WithUnfinishedUploads(ctx),
		tenantprivacy.Allow,
	)
	storedFilex, err := ctx.TenantCtx().TTx.StoredFile.Query().
		Where(
			storedfile.ID(prepared.StoredFileID),
			storedfile.UploadFailedAtIsNil(),
			storedfile.UploadSucceededAtIsNil(),
		).
		Only(ctxWithIncomplete)
	if err != nil {
		if enttenant.IsNotFound(err) {
			return e.NewHTTPErrorf(http.StatusConflict, "Upload is no longer active.")
		}
		return err
	}
	storedFilex, err = storedFilex.Update().
		SetSize(result.FileSize).
		SetSizeInStorage(result.FileInfo.Size).
		SetSha256(result.FileInfo.ChecksumSHA256).
		SetContentSha256(result.ContentSHA256).
		SetStorageCrc32c(result.StorageCRC32C).
		SetNillableMimeType(nilableNonEmptyString(result.MimeType)).
		SetUploadSucceededAt(time.Now()).
		Save(ctxWithIncomplete)
	if err != nil {
		return err
	}

	var filex *enttenant.File
	if prepared.FileID == 0 {
		// Uploads take a while, and the folder may have been deleted in the meantime.
		parentExists, err := ctx.TenantCtx().TTx.File.Query().
			Where(
				file.ID(prepared.ParentDirFileID),
				file.SpaceID(ctx.SpaceCtx().Space.ID),
				file.IsDirectory(true),
			).
			Exist(ctx)
		if err != nil {
			log.Println(err)
			return err
		}
		if !parentExists {
			return e.NewHTTPErrorf(
				http.StatusConflict,
				"The folder was deleted during the upload. Please upload the file to another folder.",
			)
		}
		filex, err = ctx.TenantCtx().TTx.File.Create().
			SetName(filename).
			SetSource(prepared.Source).
			SetIsDirectory(false).
			SetIndexedAt(time.Now()).
			SetParentID(prepared.ParentDirFileID).
			SetSpaceID(ctx.SpaceCtx().Space.ID).
			SetIsInInbox(prepared.IsInInbox).
			Save(ctx)
		if err != nil {
			// Another upload can have used the name in the meantime.
			if enttenant.IsConstraintError(err) {
				return newNameTakenError(filename)
			}
			return err
		}
		prepared.FileID = filex.ID
	} else {
		filex, err = ctx.TenantCtx().TTx.File.Get(ctx, prepared.FileID)
		if err != nil {
			return err
		}
		if filex.IsDirectory {
			return e.NewHTTPErrorf(http.StatusBadRequest, "Cannot upload versions for folders.")
		}
		if filex.Name != filename {
			filex, err = filex.Update().SetName(filename).Save(ctx)
			if err != nil {
				return err
			}
		}
	}
	prepared.FilePublicID = filex.PublicID.String()

	if err := qq.addFileVersion(ctx, filex, storedFilex); err != nil {
		log.Println(err)
		return err
	}

	return nil
}

func (qq *S3FileSystem) RemoveTemporaryObject(ctx context.Context, storagePath string, storageFilename string) error {
	if storagePath == "" || storageFilename == "" {
		return nil
	}

	if qq.bucketName == "" {
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Bucket name is empty.")
	}

	objectName, err := securejoin.SecureJoin(storagePath, storageFilename)
	if err != nil {
		log.Println(err)
		return err
	}

	return qq.RemoveObjectCompletely(ctx, objectName)
}

func (qq *S3FileSystem) SaveDerivedPDF(
	ctx context.Context,
	tenantPublicID string,
	tenantX25519Identity *age.X25519Identity,
	pdf io.Reader,
	filename string,
) (*minio.UploadInfo, string, int64, string, string, error) {
	storageFilenameWithoutExt := util.NewPublicID()
	temporaryStoragePath := pathx.S3TemporaryStoragePrefix(tenantPublicID)
	if temporaryStoragePath == "" {
		return nil, "", 0, "", "", e.NewHTTPErrorf(http.StatusInternalServerError, "Storage path is empty.")
	}

	fileInfo, storageFilename, result, err := qq.saveFile(
		ctx,
		tenantX25519Identity,
		pdf,
		filename,
		storageFilenameWithoutExt,
		temporaryStoragePath,
		nil,
	)
	if err != nil {
		storageFilename = qq.storageFilename(filename, storageFilenameWithoutExt)
		if cleanupErr := qq.RemoveTemporaryObject(ctx, temporaryStoragePath, storageFilename); cleanupErr != nil {
			log.Println(cleanupErr)
		}
	}
	return fileInfo, storageFilename, result.fileSize, result.contentSHA256, result.storageCRC32C, err
}

func (qq *S3FileSystem) RemoveTenantStoredFileObjects(
	ctx context.Context,
	filex *enttenant.StoredFile,
) error {
	filem := storedfilemodel.NewStoredFile(filex)
	objectNames := make([]string, 0, 2)
	finalObjectName, err := filem.UnsafeFinalObjectNameWithPrefix()
	if err != nil {
		return err
	}
	objectNames = append(objectNames, finalObjectName)
	temporaryObjectName, err := filem.UnsafeTempObjectNameWithPrefix()
	if err != nil {
		return err
	}
	if temporaryObjectName != finalObjectName {
		objectNames = append(objectNames, temporaryObjectName)
	}

	for _, objectName := range objectNames {
		if err := qq.RemoveObjectCompletely(ctx, objectName); err != nil {
			return err
		}
	}
	return nil
}

// RemoveObjectCompletely removes the current object and retained versions when versioning is enabled.
func (qq *S3FileSystem) RemoveObjectCompletely(ctx context.Context, objectName string) error {
	err := qq.client.RemoveObject(ctx, qq.bucketName, objectName, minio.RemoveObjectOptions{})
	if err != nil && minio.ToErrorResponse(err).Code != "NoSuchKey" {
		return err
	}

	versions := make([]minio.ObjectInfo, 0, 2)
	for object := range qq.client.ListObjects(ctx, qq.bucketName, minio.ListObjectsOptions{
		Prefix:       objectName,
		Recursive:    true,
		WithVersions: true,
	}) {
		if object.Err != nil {
			if isVersioningUnsupported(object.Err) {
				return nil
			}
			return object.Err
		}
		if object.Key == objectName {
			versions = append(versions, object)
		}
	}
	for _, version := range versions {
		if version.IsDeleteMarker {
			continue
		}
		if err := qq.client.RemoveObject(ctx, qq.bucketName, objectName, minio.RemoveObjectOptions{
			VersionID: version.VersionID,
		}); err != nil && minio.ToErrorResponse(err).Code != "NoSuchKey" {
			return err
		}
	}
	for _, version := range versions {
		if !version.IsDeleteMarker {
			continue
		}
		if err := qq.client.RemoveObject(ctx, qq.bucketName, objectName, minio.RemoveObjectOptions{
			VersionID: version.VersionID,
		}); err != nil && minio.ToErrorResponse(err).Code != "NoSuchKey" {
			return err
		}
	}
	return nil
}

// UnsafeRemoveTenantObjects removes everything a tenant has in the storage. It is unsafe because it
// does not check whether anything still uses the objects.
func (qq *S3FileSystem) UnsafeRemoveTenantObjects(ctx context.Context, tenantPublicID string) error {
	if tenantPublicID == "" {
		return errors.New("tenant has no public ID")
	}
	return qq.removeObjectsBelow(ctx, pathx.S3TenantObjectsPrefix(tenantPublicID))
}

// UnsafeRemoveAccountObjects removes everything an account has in the storage. It is unsafe because
// it does not check whether anything still uses the objects.
func (qq *S3FileSystem) UnsafeRemoveAccountObjects(ctx context.Context, accountPublicID string) error {
	if accountPublicID == "" {
		return errors.New("account has no public ID")
	}
	return qq.removeObjectsBelow(ctx, pathx.S3AccountObjectsPrefix(accountPublicID))
}

func (qq *S3FileSystem) removeObjectsBelow(ctx context.Context, prefix string) error {
	for _, withVersions := range []bool{false, true} {
		hasObjects, err := qq.hasObjectsBelow(ctx, prefix, withVersions)
		if withVersions && isVersioningUnsupported(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !hasObjects {
			continue
		}

		err = qq.removeListedObjects(ctx, prefix, withVersions)
		if err != nil {
			return err
		}
		// The client ignores some errors of the storage.
		hasObjects, err = qq.hasObjectsBelow(ctx, prefix, withVersions)
		if err != nil {
			return err
		}
		if hasObjects {
			return fmt.Errorf("storage kept objects below %s", prefix)
		}
	}
	return nil
}

func (qq *S3FileSystem) hasObjectsBelow(ctx context.Context, prefix string, withVersions bool) (bool, error) {
	// stops the listing goroutine of minio when returning before the listing is drained
	listCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	for object := range qq.client.ListObjectsIter(listCtx, qq.bucketName, minio.ListObjectsOptions{
		Prefix:       prefix,
		Recursive:    true,
		WithVersions: withVersions,
	}) {
		return object.Err == nil, object.Err
	}
	return false, ctx.Err()
}

func (qq *S3FileSystem) removeListedObjects(ctx context.Context, prefix string, withVersions bool) error {
	listCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var listErr error
	listedObjects := func(yield func(minio.ObjectInfo) bool) {
		for object := range qq.client.ListObjectsIter(listCtx, qq.bucketName, minio.ListObjectsOptions{
			Prefix:       prefix,
			Recursive:    true,
			WithVersions: withVersions,
		}) {
			if object.Err != nil {
				listErr = object.Err
				return
			}
			if !yield(object) {
				return
			}
		}
	}
	results, err := qq.client.RemoveObjectsWithIter(
		ctx, qq.bucketName, listedObjects, minio.RemoveObjectsOptions{},
	)
	if err != nil {
		return err
	}
	var removeErr error
	for result := range results {
		if result.Err != nil {
			removeErr = errors.Join(removeErr, result.Err)
		}
	}
	return errors.Join(listErr, removeErr, ctx.Err())
}

func isVersioningUnsupported(err error) bool {
	var response minio.ErrorResponse
	return errors.As(err, &response) &&
		slices.Contains([]string{"NotImplemented", "XNotImplemented", "MethodNotAllowed"}, response.Code)
}

func (qq *S3FileSystem) storedFileUploadHeartbeat(ctx ctxx.Context, storedFileID int64) func(time.Time) {
	if !ctx.IsTenantCtx() || storedFileID == 0 {
		return nil
	}
	tenantDB, ok := ctx.TenantCtx().UnsafeTenantDB()
	if !ok {
		return nil
	}
	return func(now time.Time) {
		go func() {
			heartbeatCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			ctxWithIncomplete := tenantprivacy.DecisionContext(
				enttenantschema.WithUnfinishedUploads(heartbeatCtx),
				tenantprivacy.Allow,
			)
			err := tenantDB.ReadWriteConn.StoredFile.UpdateOneID(storedFileID).
				SetUploadLastProgressAt(now).
				Exec(ctxWithIncomplete)
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				log.Println(err)
			}
		}()
	}
}

func (qq *S3FileSystem) temporaryFileUploadHeartbeat(ctx ctxx.Context, temporaryFileID int64) func(time.Time) {
	if temporaryFileID == 0 {
		return nil
	}
	return func(now time.Time) {
		go func() {
			heartbeatCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			ctxWithIncomplete := entmainschema.WithUnfinishedUploads(heartbeatCtx)
			err := ctx.MainCtx().UnsafeMainDB().ReadWriteConn.TemporaryFile.UpdateOneID(temporaryFileID).
				SetUploadLastProgressAt(now).
				Exec(ctxWithIncomplete)
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				log.Println(err)
			}
		}()
	}
}

func (qq *S3FileSystem) verifyObject(
	ctx context.Context,
	objectName string,
	expectedSize int64,
	expectedSHA256 string,
) error {
	if expectedSHA256 == "" {
		return errors.New("stored object sha256 is missing")
	}

	size, actualSHA256, err := qq.objectSHA256(ctx, objectName)
	if err != nil {
		return err
	}
	if size != expectedSize {
		return fmt.Errorf("%w: size %d, want %d", errStoredObjectMismatch, size, expectedSize)
	}
	if actualSHA256 != expectedSHA256 {
		return fmt.Errorf("%w: sha256", errStoredObjectMismatch)
	}
	return nil
}

func (qq *S3FileSystem) objectSHA256(ctx context.Context, objectName string) (int64, string, error) {
	object, err := qq.client.GetObject(ctx, qq.bucketName, objectName, minio.GetObjectOptions{})
	if err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	size, readErr := io.Copy(hasher, object)
	closeErr := object.Close()
	if readErr != nil {
		return 0, "", readErr
	}
	if closeErr != nil {
		return 0, "", closeErr
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}

func nilableString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func nilableNonEmptyString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func randomConversionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (qq *S3FileSystem) copyVerifiedTemporaryTenantObject(
	ctx context.Context,
	filex *enttenant.StoredFile,
	tmpObjectName string,
	destObjectName string,
) error {
	expectedSHA256 := filex.Sha256
	_, err := qq.client.CopyObject(ctx, minio.CopyDestOptions{
		Bucket: qq.bucketName,
		Object: destObjectName,
	}, minio.CopySrcOptions{
		Bucket: qq.bucketName,
		Object: tmpObjectName,
	})
	if err == nil {
		err = qq.verifyObject(ctx, destObjectName, filex.SizeInStorage, expectedSHA256)
		if !errors.Is(err, errStoredObjectMismatch) {
			return err
		}
	}

	// A failed copy response can still mean the server wrote the destination.
	// Check the source before replacing it and leave retained versions alone.
	if err := qq.verifyObject(ctx, tmpObjectName, filex.SizeInStorage, expectedSHA256); err != nil {
		return err
	}
	return qq.putVerifiedTransformedObject(
		ctx,
		tmpObjectName,
		destObjectName,
		filex.SizeInStorage,
		expectedSHA256,
	)
}

func (qq *S3FileSystem) putVerifiedTransformedObject(
	ctx context.Context,
	sourceObjectName string,
	destObjectName string,
	expectedSize int64,
	expectedSHA256 string,
) error {
	source, err := qq.client.GetObject(ctx, qq.bucketName, sourceObjectName, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer func() {
		if err := source.Close(); err != nil {
			log.Println(err)
		}
	}()

	_, err = qq.client.PutObject(ctx, qq.bucketName, destObjectName, source, expectedSize, minio.PutObjectOptions{
		NumThreads: 2,
	})
	if err != nil {
		return err
	}
	return qq.verifyObject(ctx, destObjectName, expectedSize, expectedSHA256)
}

func (qq *S3FileSystem) storageFilename(originalFilename, storageFilenameWithoutExt string) string {
	fileExtension := filepath.Ext(originalFilename)
	return storageFilenameWithoutExt + fileExtension + ".gz.age"
}

func (qq *S3FileSystem) saveFile(
	ctx context.Context,
	// passed in because PersistTemporaryTenantFile has no TenantContext
	x25519Identity *age.X25519Identity,
	fileToSave io.Reader,
	originalFilename string,
	storageFilenameWithoutExt string,
	storagePrefix string,
	onRawProgress func(time.Time),
) (*minio.UploadInfo, string, savedFileResult, error) {
	if !qq.disableFileEncryption && x25519Identity == nil {
		return nil, "", savedFileResult{}, errMissingFileIdentity
	}
	originalFilename = filepath.Clean(originalFilename)
	if !filenamex.IsAllowed(originalFilename) {
		log.Println("invalid filename")
		return nil, "", savedFileResult{}, NewFilenameError(originalFilename)
	}

	fileExtension := filepath.Ext(originalFilename)
	// commented because files don't need an extension...
	// log.Println("invalid filename")
	// return nil, "", 0, e.NewHTTPErrorf(http.StatusBadRequest, "File has no extension.")

	// FIXME PublicID or private ID? does anybody see filenames?
	//		 public could be useful if somebody gets access to storage, but has no list priviledges
	//		 so he cannot iterate over all files;
	//		 public id also has advantage that we don't run into conflicts if a transaction fails
	//		 and we get on orphaned file in object storage;
	//		 PublicID also protects better against accessing files of another tenant through
	//		 programming mistackes
	storageFilename := storageFilenameWithoutExt + fileExtension + ".gz.age"

	objectName, err := securejoin.SecureJoin(storagePrefix, storageFilename)
	if err != nil {
		log.Println(err)
		return nil, "", savedFileResult{}, err
	}

	if qq.bucketName == "" {
		return nil, "", savedFileResult{}, e.NewHTTPErrorf(http.StatusInternalServerError, "Bucket name is empty.")
	}

	// database contraints should verify that each file just exists once, but this just
	// provides additional safety against accidental overwriting a file, for example if the
	// same PublicID is generated twice
	_, err = qq.client.StatObject(ctx, qq.bucketName, objectName, minio.StatObjectOptions{})
	if err == nil {
		log.Printf("filename already exists, should never happen, objectName was %s", objectName)
		return nil, "", savedFileResult{}, e.NewHTTPErrorf(http.StatusInternalServerError, "Filename already exists.")
	}
	if minio.ToErrorResponse(err).Code != "NoSuchKey" {
		log.Println(err)
		return nil, "", savedFileResult{}, e.NewHTTPErrorf(http.StatusInternalServerError, couldNotSaveFileMessage)
	}

	// can maybe be further optimized by using a pipe for each step, but separating
	// the slow network write from encryption and compression should already bring the biggest
	// benefit, see also:
	// https://chatgpt.com/c/67f29855-e4ac-8000-9305-a5b63137e799
	pipeReader, pipeWriter := io.Pipe()
	resultCh := make(chan savedFileResult, 1)
	go func() {
		// PutObject can return while this goroutine is still reading the upload.
		var err error
		result := savedFileResult{}
		defer func() {
			if r := recover(); r != nil {
				recoverx.LogPanic("save file transform", r)
				result.err = errors.New("save file transform failed")
				_ = pipeWriter.CloseWithError(result.err)
			}
			resultCh <- result
		}()

		contentHasher := sha256.New()
		storageHasher := sha256.New()
		crc32cHasher := crc32.New(crc32.MakeTable(crc32.Castagnoli))
		metricWriter := &hashingWriter{
			w:      pipeWriter,
			sha256: storageHasher,
			crc32c: crc32cHasher,
		}

		rawReader := fileToSave
		if onRawProgress != nil {
			rawReader = &heartbeatReader{r: rawReader, onProgress: onRawProgress}
		}

		var gzipInputWriter io.Writer
		gzipInputWriter = metricWriter
		var encryptorx io.WriteCloser // necessary outside condition to close in correct order

		if !qq.disableFileEncryption {
			// gzip first, then encrypt because encryption randomizes data and is less efficient to
			// compress than the file directly
			encryptorx, err = age.Encrypt(metricWriter, x25519Identity.Recipient())
			if err != nil {
				log.Println(err)
				result.err = err
				_ = pipeWriter.CloseWithError(err)
				return
			}
			gzipInputWriter = encryptorx
		}

		gzipWriter := gzip.NewWriter(gzipInputWriter)

		var errs firstErr
		result.fileSize, err = io.Copy(gzipWriter, io.TeeReader(rawReader, contentHasher))
		errs.set(err)
		if err != nil {
			log.Println(err)
		}

		// IMPORTANT
		// order is important; pipeWriter last, not sure about gzipWriter and encryptor...
		err = gzipWriter.Close()
		errs.set(err)
		if !qq.disableFileEncryption {
			err = encryptorx.Close()
			errs.set(err)
		}
		if errs.err != nil {
			_ = pipeWriter.CloseWithError(errs.err)
			result.err = errs.err
			return
		}
		errs.set(pipeWriter.Close())

		result.err = errs.err
		result.contentSHA256 = hex.EncodeToString(contentHasher.Sum(nil))
		result.storageSize = metricWriter.count
		result.storageSHA256 = hex.EncodeToString(storageHasher.Sum(nil))
		result.storageCRC32C = base64.StdEncoding.EncodeToString(crc32cHasher.Sum(nil))
		if result.err != nil {
			log.Println(result.err)
		}
	}()

	// log.Println("debug: 001b")

	// TODO prefix
	// TODO checksum automatically?
	fileInfo, err := qq.client.PutObject(ctx, qq.bucketName, objectName, pipeReader, -1, minio.PutObjectOptions{
		ContentType:     "", // we don't have it yet... request header is not reliable and has strange values like `application/*`
		ContentEncoding: "", // gzip is not correct because encrypted... // TODO octet-stream or nothing?
		// ContentEncoding: "gzip",
		// ServerSideEncryption: nil,
		// https://min.io/docs/minio/linux/administration/object-management/object-retention.html#minio-object-locking-retention-modes
		// legal hold is complementary to retention
		// LegalHold: "", // TODO optional? per space?
		// Mode:      "", // retention
		Progress: nil,

		// reduces memory usage significantly
		NumThreads:            2,
		PartSize:              8 * 1024 * 1024, // default is 16 MB with 4 workers, 5MB is minimum, reduces memory usage
		ConcurrentStreamParts: true,

		/*
			UserMetadata:            nil,
			UserTags:                nil,
			Progress:                nil, // can be used for progress bar, may require objectSize to be set
			ContentDisposition:      "",
			ContentLanguage:         "",
			CacheControl:            "",
			Expires:                 time.Time{},
			RetainUntilDate:         time.Time{},
			NumThreads:              0,
			StorageClass:            "",
			WebsiteRedirectLocation: "",
			PartSize:                0,
			SendContentMd5:          false,
			DisableContentSha256:    false,
			DisableMultipart:        false,

			AutoChecksum:          0,
			Checksum:              0,
			ConcurrentStreamParts: false,
			Internal:              minio.AdvancedPutOptions{},
		*/
	})
	if err != nil {
		_ = pipeReader.CloseWithError(err)
		result := <-resultCh
		if result.err != nil {
			log.Println(result.err)
			if errors.Is(result.err, errUploadTooLarge) {
				return nil, "", result, result.err
			}
			if isBadUploadReadError(result.err) {
				return nil, "", result, e.NewHTTPErrorf(http.StatusBadRequest, "Malformed upload body.")
			}
		}
		log.Println(err)
		return nil, "", savedFileResult{}, e.NewHTTPErrorf(http.StatusInternalServerError, couldNotSaveFileMessage)
	}
	_ = pipeReader.Close()

	// A failed write only owns the version it just created. An earlier
	// version can still be needed to recover the file.
	removeFailedWrite := func() {
		options := minio.RemoveObjectOptions{VersionID: fileInfo.VersionID}
		if err := qq.client.RemoveObject(ctx, qq.bucketName, objectName, options); err != nil {
			log.Println(err)
		}
	}

	result := <-resultCh
	if result.err != nil {
		removeFailedWrite()
		if errors.Is(result.err, errUploadTooLarge) {
			return nil, "", result, result.err
		}
		if isBadUploadReadError(result.err) {
			return nil, "", result, e.NewHTTPErrorf(http.StatusBadRequest, "Malformed upload body.")
		}
		return nil, "", result, e.NewHTTPErrorf(http.StatusInternalServerError, couldNotSaveFileMessage)
	}

	fileInfo.Size = result.storageSize
	fileInfo.ChecksumSHA256 = result.storageSHA256
	fileInfo.ChecksumCRC32C = result.storageCRC32C
	fileInfo.ChecksumMode = minio.ChecksumFullObjectMode.String()

	if err := qq.verifyObject(ctx, objectName, result.storageSize, result.storageSHA256); err != nil {
		log.Println(err)
		removeFailedWrite()
		return nil, "", result, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not verify stored file.")
	}

	return &fileInfo, storageFilename, result, nil
}

func isBadUploadReadError(err error) bool {
	return errors.Is(err, io.ErrUnexpectedEOF)
}

func (qq *S3FileSystem) x25519Identity(ctx ctxx.Context, objectNameOrStoragePrefix string) (*age.X25519Identity, error) {
	// is this implementation robust enough?

	if ctx.IsTenantCtx() && strings.HasPrefix(objectNameOrStoragePrefix, pathx.S3TenantPrefix()) {
		return ctx.TenantCtx().Tenant.X25519IdentityEncrypted.Identity(), nil
	}

	if strings.HasPrefix(objectNameOrStoragePrefix, pathx.S3AccountPrefix()) &&
		encryptor.NilableX25519MainIdentity != nil {
		return encryptor.NilableX25519MainIdentity, nil
	}

	return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not get x25519 identity.")
}

func (qq *S3FileSystem) PrepareTemporaryAccountUpload(
	ctx ctxx.Context,
	mainTx *entmain.Tx,
	originalFilename string,
	uploadToken string,
	fileIndex int,
	expiresAt time.Time,
) (*PreparedAccountUpload, error) {
	return qq.PrepareTemporaryAccountUploadWithSource(
		ctx,
		mainTx,
		originalFilename,
		uploadToken,
		fileIndex,
		expiresAt,
		filesource.PWAOSOpen,
	)
}

func (qq *S3FileSystem) PrepareTemporaryAccountUploadWithSource(
	ctx ctxx.Context,
	mainTx *entmain.Tx,
	originalFilename string,
	uploadToken string,
	fileIndex int,
	expiresAt time.Time,
	source filesource.FileSource,
) (*PreparedAccountUpload, error) {
	originalFilename = filepath.Clean(originalFilename)
	if !filenamex.IsAllowed(originalFilename) {
		log.Println("invalid filename")
		return nil, NewFilenameError(originalFilename)
	}

	storageFilenameWithoutExt := fmt.Sprintf("%s-%06d", uploadToken, fileIndex)
	storagePrefix := pathx.S3TemporaryAccountStoragePrefix(ctx.MainCtx().Account.PublicID.String())
	storageFilename := qq.storageFilename(originalFilename, storageFilenameWithoutExt)

	now := time.Now()
	temporaryFile, err := mainTx.TemporaryFile.Create().
		SetOwner(ctx.MainCtx().Account).
		SetFilename(originalFilename).
		SetSource(source).
		SetSizeInStorage(0).
		SetStorageType(storagetype.S3).
		SetBucketName(qq.bucketName).
		SetStoragePath(storagePrefix).
		SetStorageFilename(storageFilename).
		SetUploadToken(uploadToken).
		SetUploadStartedAt(now).
		SetUploadLastProgressAt(now).
		SetExpiresAt(expiresAt).
		Save(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return &PreparedAccountUpload{
		TemporaryFileID:           temporaryFile.ID,
		OriginalFilename:          originalFilename,
		StorageFilenameWithoutExt: storageFilenameWithoutExt,
		StorageFilename:           storageFilename,
		StoragePath:               storagePrefix,
	}, nil
}

func (qq *S3FileSystem) UploadPreparedTemporaryAccountFile(
	ctx ctxx.Context,
	fileToSave io.Reader,
	prepared *PreparedAccountUpload,
) (*PreparedUploadResult, error) {
	nilableUploadLimitBytes, err := qq.NilableEffectiveUploadSizeLimitBytes(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	limitedFileToSave := fileToSave
	if nilableUploadLimitBytes != nil {
		limitedFileToSave = &maxBytesReader{r: fileToSave, max: *nilableUploadLimitBytes}
	}
	mimeReader := &mimeSniffingReader{r: limitedFileToSave}

	fileInfo, fileSize, contentSHA256, storageCRC32C, err := qq.uploadPreparedFileWithParams(
		ctx,
		mimeReader,
		prepared.OriginalFilename,
		prepared.StorageFilenameWithoutExt,
		prepared.StoragePath,
		prepared.StorageFilename,
		qq.temporaryFileUploadHeartbeat(ctx, prepared.TemporaryFileID),
	)
	if err != nil {
		if errors.Is(err, errUploadTooLarge) && nilableUploadLimitBytes != nil {
			return nil, qq.uploadTooLargeError(*nilableUploadLimitBytes)
		}
		return nil, err
	}
	if fileSize == 0 {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, emptyUploadMessage)
	}

	if nilableUploadLimitBytes != nil && fileSize > *nilableUploadLimitBytes {
		return nil, qq.uploadTooLargeError(*nilableUploadLimitBytes)
	}

	return &PreparedUploadResult{
		FileInfo:      fileInfo,
		FileSize:      fileSize,
		ContentSHA256: contentSHA256,
		StorageCRC32C: storageCRC32C,
		MimeType:      mimeReader.MimeType(),
	}, nil
}

func (qq *S3FileSystem) uploadPreparedFileWithParams(
	ctx ctxx.Context,
	fileToSave io.Reader,
	originalFilename string,
	storageFilenameWithoutExt string,
	storagePath string,
	expectedStorageFilename string,
	onRawProgress func(time.Time),
) (*minio.UploadInfo, int64, string, string, error) {
	x25519Identity, err := qq.x25519Identity(ctx, storagePath)
	if err != nil {
		log.Println(err)
		return nil, 0, "", "", err
	}

	fileInfo, storageFilename, result, err := qq.saveFile(
		ctx,
		x25519Identity,
		fileToSave,
		originalFilename,
		storageFilenameWithoutExt,
		storagePath,
		onRawProgress,
	)
	if err != nil {
		log.Println(err)
		return nil, 0, "", "", err
	}

	if storageFilename != expectedStorageFilename {
		log.Println("storage filename mismatch", storageFilename, expectedStorageFilename)
		return nil, 0, "", "", e.NewHTTPErrorf(http.StatusInternalServerError, "Storage filename mismatch.")
	}

	return fileInfo, result.fileSize, result.contentSHA256, result.storageCRC32C, nil
}

func (qq *S3FileSystem) FinalizePreparedTemporaryAccountUpload(
	ctx ctxx.Context,
	mainTx *entmain.Tx,
	prepared *PreparedAccountUpload,
	result *PreparedUploadResult,
) error {
	ctxWithIncomplete := entmainschema.WithUnfinishedUploads(ctx)
	return mainTx.TemporaryFile.
		UpdateOneID(prepared.TemporaryFileID).
		SetSize(result.FileSize).
		SetSizeInStorage(result.FileInfo.Size).
		SetSha256(result.FileInfo.ChecksumSHA256).
		SetContentSha256(result.ContentSHA256).
		SetStorageCrc32c(result.StorageCRC32C).
		SetNillableMimeType(nilableNonEmptyString(result.MimeType)).
		SetUploadSucceededAt(time.Now()).
		Exec(ctxWithIncomplete)
}

func (qq *S3FileSystem) ensureStoredFileSHA256(
	ctx context.Context,
	filex *enttenant.StoredFile,
	objectName string,
) (*enttenant.StoredFile, error) {
	if filex.Sha256 != "" {
		return filex, nil
	}

	size, storageSHA256, err := qq.objectSHA256(ctx, objectName)
	if err != nil {
		return nil, err
	}
	if size != filex.SizeInStorage {
		return nil, fmt.Errorf("stored object size mismatch: got %d, want %d", size, filex.SizeInStorage)
	}
	ctxWithIncomplete := tenantprivacy.DecisionContext(
		enttenantschema.WithUnfinishedUploads(ctx),
		tenantprivacy.Allow,
	)
	return filex.Update().SetSha256(storageSHA256).Save(ctxWithIncomplete)
}

func (qq *S3FileSystem) PersistTemporaryTenantFile(
	ctx context.Context,
	tenantX25519Identity *age.X25519Identity,
	filex *enttenant.StoredFile,
) error {
	filem := storedfilemodel.NewStoredFile(filex)

	destObjectName, err := filem.UnsafeFinalObjectNameWithPrefix()
	if err != nil {
		log.Println(err)
		return err
	}

	tmpObjectName, err := filem.UnsafeTempObjectNameWithPrefix()
	if err != nil {
		log.Println(err)
		return err
	}

	// A verified destination means the copy succeeded before its database update.
	filex, err = qq.ensureStoredFileSHA256(ctx, filex, tmpObjectName)
	if err != nil {
		return err
	}

	fromAccount := strings.HasPrefix(tmpObjectName, pathx.S3AccountPrefix()+"/")
	err = qq.verifyObject(ctx, destObjectName, filex.SizeInStorage, filex.Sha256)
	if err == nil && fromAccount && !qq.disableFileEncryption {
		// The old worker could save the new checksum before marking the copy
		// complete. A matching object may still use the account key instead.
		destination, verifyErr := qq.UnsafeVerifyStoredObject(ctx, tenantX25519Identity, destObjectName)
		if errors.Is(verifyErr, age.ErrIncorrectIdentity) {
			err = errStoredObjectMismatch
		} else if verifyErr != nil {
			return verifyErr
		} else if err := destination.Close(); err != nil {
			return err
		}
	}
	if err == nil {
		return filex.Update().SetCopiedToFinalDestinationAt(time.Now()).Exec(ctx)
	}
	destinationMismatch := errors.Is(err, errStoredObjectMismatch)
	// Only a complete read can establish a mismatch. Retry other errors
	// without modifying what may be the only remaining good copy.
	if !destinationMismatch && minio.ToErrorResponse(err).Code != "NoSuchKey" {
		return err
	}

	tenantPrefix := pathx.S3TenantPrefix()
	if !strings.HasPrefix(destObjectName, tenantPrefix) ||
		(!fromAccount && !strings.HasPrefix(tmpObjectName, tenantPrefix)) {
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not copy temporary file.")
	}
	if fromAccount {
		return qq.persistAccountUpload(
			ctx, tenantX25519Identity, filex, tmpObjectName, destObjectName, destinationMismatch,
		)
	}
	if destinationMismatch {
		if err := qq.verifyObject(ctx, tmpObjectName, filex.SizeInStorage, filex.Sha256); err != nil {
			return err
		}
	}
	if err := qq.copyVerifiedTemporaryTenantObject(ctx, filex, tmpObjectName, destObjectName); err != nil {
		return err
	}
	return filex.Update().SetCopiedToFinalDestinationAt(time.Now()).Exec(ctx)
}

// Older uploads can still have a temporary object encrypted with the account key.
func (qq *S3FileSystem) persistAccountUpload(
	ctx context.Context,
	tenantX25519Identity *age.X25519Identity,
	filex *enttenant.StoredFile,
	tmpObjectName, destObjectName string,
	destinationMismatch bool,
) error {
	storageFilenameWithoutExt, err := storageFilenameStem(filex.Filename, filex.StorageFilename)
	if err != nil {
		return err
	}
	if !qq.disableFileEncryption && tenantX25519Identity == nil {
		return errMissingFileIdentity
	}
	mainX25519Identity := encryptor.NilableX25519MainIdentity
	if mainX25519Identity == nil {
		log.Println("App not unlocked yet.")
		return e.NewHTTPErrorf(http.StatusInternalServerError, "App not unlocked yet.")
	}

	// Re-encrypt the exact snapshot that passed verification. A second
	// download could return different bytes under the same object name.
	source, err := qq.UnsafeVerifyStoredObject(ctx, mainX25519Identity, tmpObjectName)
	if err != nil {
		return err
	}
	defer func() {
		if err := source.Close(); err != nil {
			log.Println(err)
		}
	}()
	if source.StorageSHA256() != filex.Sha256 || source.StorageSize() != filex.SizeInStorage ||
		(filex.ContentSha256 != "" && source.ContentSHA256() != filex.ContentSha256) ||
		(filex.Size != 0 && source.ContentSize() != filex.Size) {
		return errStoredObjectMismatch
	}
	tmpFile, err := qq.openStoredContent(
		io.NewSectionReader(source.file, 0, source.StorageSize()), mainX25519Identity,
	)
	if err != nil {
		log.Println(err)
		return err
	}
	defer func() {
		if err := tmpFile.Close(); err != nil {
			log.Println(err)
		}
	}()

	// Re-encryption uses saveFile, which only writes to an absent key.
	// The source was verified above. Do not purge retained versions.
	if destinationMismatch {
		if err := qq.client.RemoveObject(ctx, qq.bucketName, destObjectName, minio.RemoveObjectOptions{}); err != nil {
			return err
		}
	}
	fileInfo, _, result, err := qq.saveFile(
		ctx,
		tenantX25519Identity,
		tmpFile,
		filex.Filename,
		storageFilenameWithoutExt,
		filex.StoragePath,
		nil,
	)
	if err != nil {
		log.Println(err)
		return err
	}

	// Re-encryption changes the stored bytes. Switch readers and their
	// checksums together so a failed update keeps the temporary copy usable.
	return filex.Update().
		SetSizeInStorage(fileInfo.Size).
		SetSha256(fileInfo.ChecksumSHA256).
		SetContentSha256(result.contentSHA256).
		SetStorageCrc32c(result.storageCRC32C).
		SetCopiedToFinalDestinationAt(time.Now()).
		Exec(ctx)
}

func (qq *S3FileSystem) addFileVersion(ctx ctxx.Context, filex *enttenant.File, storedFilex *enttenant.StoredFile) error {
	latestVersion, err := ctx.TenantCtx().TTx.FileVersion.Query().
		Where(fileversion.FileID(filex.ID)).
		Order(fileversion.ByVersionNumber(sql.OrderDesc())).
		First(ctx)
	if err != nil && !enttenant.IsNotFound(err) {
		log.Println(err)
		return err
	}
	versionNumber := 1
	if err == nil {
		versionNumber = latestVersion.VersionNumber + 1
	}
	if _, err := ctx.TenantCtx().TTx.FileVersion.Create().
		SetFileID(filex.ID).
		SetStoredFileID(storedFilex.ID).
		SetVersionNumber(versionNumber).
		Save(ctx); err != nil {
		return err
	}

	if err := filex.Update().
		SetOcrContent("").
		ClearOcrSuccessAt().
		SetOcrRetryCount(0).
		SetOcrLastTriedAt(time.Time{}).
		ClearIsOcrContentFromMarkdown().
		SetOcrMarkdown("").
		ClearOcrMarkdownSuccessAt().
		SetOcrMarkdownRetryCount(0).
		ClearOcrMarkdownLastTriedAt().
		Exec(ctx); err != nil {
		return err
	}
	return nil
}

// near duplicate in FileSystem
func (qq *S3FileSystem) UpdateMimeType(ctx ctxx.Context, force bool, filex *storedfilemodel.StoredFile) (string, error) {
	if filex.Data.MimeType != "" && !force {
		return filex.Data.MimeType, nil
	}

	mimeType, err := qq.DetectMimeType(ctx, filex)
	if err != nil {
		return "", err
	}
	filex.Data, err = filex.Data.Update().SetMimeType(mimeType).Save(ctx)
	if err != nil {
		return "", err
	}

	return mimeType, nil
}

func (qq *S3FileSystem) UpdateMimeTypeAfterFinalization(
	ctx ctxx.Context,
	force bool,
	storedFileID int64,
) (string, error) {
	tenantDB, ok := ctx.TenantCtx().UnsafeTenantDB()
	if !ok {
		return "", e.NewHTTPErrorf(http.StatusInternalServerError, tenantDatabaseNotFoundMessage)
	}

	storedFilex, err := tenantDB.ReadOnlyConn.StoredFile.Get(ctx, storedFileID)
	if err != nil {
		log.Println(err)
		return "", err
	}
	if storedFilex.MimeType != "" && !force {
		return storedFilex.MimeType, nil
	}

	mimeType, err := qq.DetectMimeType(ctx, storedfilemodel.NewStoredFile(storedFilex))
	if err != nil {
		return "", err
	}

	if err := tenantDB.ReadWriteConn.StoredFile.UpdateOneID(storedFileID).
		SetMimeType(mimeType).
		Exec(ctx); err != nil && !enttenant.IsNotFound(err) {
		log.Println(err)
		return "", err
	}

	return mimeType, nil
}

func (qq *S3FileSystem) DetectMimeType(ctx ctxx.Context, filex *storedfilemodel.StoredFile) (string, error) {
	obj, err := qq.OpenFile(ctx, filex)
	if err != nil {
		log.Println(err)
		return "", e.NewHTTPErrorf(http.StatusInternalServerError, "")
	}
	defer func() {
		if err := obj.Close(); err != nil {
			log.Println(err)
		}
	}()

	mimeType, err := detectMIME(obj)
	if err != nil {
		log.Println(err)
		return "", e.NewHTTPErrorf(http.StatusInternalServerError, "")
	}

	return mimeType, nil
}

func (qq *S3FileSystem) EnsureTenantStorageLimit(ctx ctxx.Context, incomingUploadedBytes int64) error {
	return qq.storageQuota.EnsureTenantStorageLimit(ctx, incomingUploadedBytes)
}

func (qq *S3FileSystem) EnsureUploadSizeLimit(ctx ctxx.Context, incomingUploadedBytes int64) error {
	if incomingUploadedBytes <= 0 {
		return nil
	}

	nilableUploadLimitBytes, err := qq.NilableEffectiveUploadSizeLimitBytes(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	if nilableUploadLimitBytes == nil {
		return nil
	}

	if incomingUploadedBytes > *nilableUploadLimitBytes {
		return qq.uploadTooLargeError(*nilableUploadLimitBytes)
	}

	return nil
}

func (qq *S3FileSystem) NilableEffectiveUploadSizeLimitBytes(ctx ctxx.Context) (*int64, error) {
	globalLimitBytes, err := qq.globalUploadSizeLimitBytes(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	effectiveLimitBytes := globalLimitBytes
	if ctx.IsTenantCtx() {
		nilableTenantOverride := ctx.TenantCtx().Tenant.MaxUploadSizeMibOverride
		if nilableTenantOverride != nil {
			effectiveLimitBytes = *nilableTenantOverride * bytesPerMiB
		}
	}

	if effectiveLimitBytes <= 0 {
		return nil, nil
	}

	return &effectiveLimitBytes, nil
}

func (qq *S3FileSystem) globalUploadSizeLimitBytes(ctx ctxx.Context) (int64, error) {
	client := ctx.MainCtx().MainTx.SystemConfig
	if mainDB := ctx.MainCtx().UnsafeMainDB(); mainDB != nil {
		client = mainDB.ReadOnlyConn.SystemConfig
	}
	systemConfigx, err := client.Query().
		Select(systemconfig.FieldMaxUploadSizeMib).
		First(ctx)
	if err != nil {
		log.Println(err)
		return 0, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not verify upload size limit.")
	}

	if systemConfigx.MaxUploadSizeMib <= 0 {
		return 0, nil
	}

	return systemConfigx.MaxUploadSizeMib * bytesPerMiB, nil
}

func (qq *S3FileSystem) uploadTooLargeError(maxUploadSizeBytes int64) error {
	if maxUploadSizeBytes <= 0 {
		return e.NewHTTPErrorf(http.StatusRequestEntityTooLarge, "Upload is too large.")
	}

	return e.NewHTTPErrorf(
		http.StatusRequestEntityTooLarge,
		"Upload is too large. Maximum allowed size is %s.",
		fileutil.FormatSize(maxUploadSizeBytes),
	)
}
