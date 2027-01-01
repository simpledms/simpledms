package filesystem

import (
	"context"
	"errors"
	"log"
	"path"
	"slices"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/db/enttenant"
	entdocumentnote "github.com/simpledms/simpledms/db/enttenant/documentnote"
	entfile "github.com/simpledms/simpledms/db/enttenant/file"
	entfilepropertyassignment "github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	entfileversion "github.com/simpledms/simpledms/db/enttenant/fileversion"
	"github.com/simpledms/simpledms/db/enttenant/objectremoval"
	"github.com/simpledms/simpledms/db/enttenant/predicate"
	entpreviewconversion "github.com/simpledms/simpledms/db/enttenant/previewconversion"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	entstoredfile "github.com/simpledms/simpledms/db/enttenant/storedfile"
	enttagassignment "github.com/simpledms/simpledms/db/enttenant/tagassignment"
	entwebdavresource "github.com/simpledms/simpledms/db/enttenant/webdavresource"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/pathx"
	"github.com/simpledms/simpledms/util/filenamex"
)

const (
	// keeps the number of parameters of a query far below the limit of SQLite
	permanentDeletionBatchSize = 500
	objectRemovalBatchSize     = 100
)

// PermanentFileDeletion deletes files with everything that belongs to them. The database and the
// object storage cannot share a transaction, so UnsafeDeleteFiles queues the objects and
// RemoveQueuedObjects removes them once the deletion has been committed.
type PermanentFileDeletion struct {
	fileSystem *S3FileSystem
}

func NewPermanentFileDeletion(fileSystem *S3FileSystem) *PermanentFileDeletion {
	return &PermanentFileDeletion{
		fileSystem: fileSystem,
	}
}

// UnsafeDeleteFiles deletes the files and everything that references them; the stored files of
// their versions are deleted too, unless something else still uses them.
//
// It is unsafe because it bypasses the privacy rules: stored files are only accessible through the
// files that get deleted. Callers must check before that the user may delete all files.
func (qq *PermanentFileDeletion) UnsafeDeleteFiles(
	ctx context.Context,
	tx *enttenant.Tx,
	tenantPublicID string,
	fileIDs []int64,
) error {
	ctxWithPrivacyBypass := privacy.DecisionContext(ctx, privacy.Allow)
	for batch := range slices.Chunk(fileIDs, permanentDeletionBatchSize) {
		storedFiles, err := qq.deleteFiles(ctxWithPrivacyBypass, tx, batch)
		if err != nil {
			return err
		}
		if err := qq.queueObjects(ctxWithPrivacyBypass, tx, tenantPublicID, storedFiles); err != nil {
			return err
		}
	}
	return nil
}

func (qq *PermanentFileDeletion) deleteFiles(
	ctxWithPrivacyBypass context.Context,
	tx *enttenant.Tx,
	fileIDs []int64,
) ([]*enttenant.StoredFile, error) {
	storedFileIDs, err := qq.versionStoredFileIDs(
		ctxWithPrivacyBypass,
		tx,
		entfileversion.FileIDIn(fileIDs...),
	)
	if err != nil {
		return nil, err
	}

	_, err = tx.TagAssignment.Delete().
		Where(enttagassignment.FileIDIn(fileIDs...)).
		Exec(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	_, err = tx.FilePropertyAssignment.Delete().
		Where(entfilepropertyassignment.FileIDIn(fileIDs...)).
		Exec(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	_, err = tx.DocumentNote.Delete().
		Where(entdocumentnote.FileIDIn(fileIDs...)).
		Exec(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	_, err = tx.WebDAVResource.Delete().
		Where(entwebdavresource.FileIDIn(fileIDs...)).
		Exec(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	_, err = tx.FileVersion.Delete().
		Where(entfileversion.FileIDIn(fileIDs...)).
		Exec(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	_, err = tx.File.Delete().
		Where(entfile.IDIn(fileIDs...)).
		Exec(enttenantschema.SkipSoftDelete(ctxWithPrivacyBypass))
	if err != nil {
		log.Println(err)
		return nil, err
	}

	stillUsedStoredFileIDs, err := qq.versionStoredFileIDs(
		ctxWithPrivacyBypass,
		tx,
		entfileversion.StoredFileIDIn(storedFileIDs...),
	)
	if err != nil {
		return nil, err
	}
	var unusedStoredFileIDs []int64
	for _, storedFileID := range storedFileIDs {
		if !slices.Contains(stillUsedStoredFileIDs, storedFileID) {
			unusedStoredFileIDs = append(unusedStoredFileIDs, storedFileID)
		}
	}

	return qq.deleteStoredFiles(ctxWithPrivacyBypass, tx, unusedStoredFileIDs)
}

func (qq *PermanentFileDeletion) versionStoredFileIDs(
	ctxWithPrivacyBypass context.Context,
	tx *enttenant.Tx,
	where predicate.FileVersion,
) ([]int64, error) {
	versions, err := tx.FileVersion.Query().Where(where).All(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	storedFileIDs := make([]int64, 0, len(versions))
	for _, version := range versions {
		storedFileIDs = append(storedFileIDs, version.StoredFileID)
	}
	return storedFileIDs, nil
}

// deleteStoredFiles deletes the stored files together with their previews.
func (qq *PermanentFileDeletion) deleteStoredFiles(
	ctxWithPrivacyBypass context.Context,
	tx *enttenant.Tx,
	storedFileIDs []int64,
) ([]*enttenant.StoredFile, error) {
	if len(storedFileIDs) == 0 {
		return nil, nil
	}

	previewReferences, err := tx.PreviewConversion.Query().
		Where(entpreviewconversion.PreviewStoredFileIDIn(storedFileIDs...)).
		All(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	webDAVReferences, err := tx.WebDAVResource.Query().
		Where(entwebdavresource.StoredFileIDIn(storedFileIDs...)).
		All(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	var referencedIDs []int64
	for _, conversion := range previewReferences {
		referencedIDs = append(referencedIDs, *conversion.PreviewStoredFileID)
	}
	for _, resource := range webDAVReferences {
		referencedIDs = append(referencedIDs, *resource.StoredFileID)
	}
	storedFileIDs = slices.DeleteFunc(storedFileIDs, func(id int64) bool {
		return slices.Contains(referencedIDs, id)
	})
	if len(storedFileIDs) == 0 {
		return nil, nil
	}

	conversions, err := tx.PreviewConversion.Query().
		Where(entpreviewconversion.SourceStoredFileIDIn(storedFileIDs...)).
		All(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	candidateIDs := slices.Clone(storedFileIDs)
	for _, conversion := range conversions {
		if conversion.PreviewStoredFileID != nil {
			candidateIDs = append(candidateIDs, *conversion.PreviewStoredFileID)
		}
	}
	_, err = tx.PreviewConversion.Delete().
		Where(entpreviewconversion.SourceStoredFileIDIn(storedFileIDs...)).
		Exec(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	slices.Sort(candidateIDs)
	candidateIDs = slices.Compact(candidateIDs)
	usedIDs, err := qq.versionStoredFileIDs(
		ctxWithPrivacyBypass, tx, entfileversion.StoredFileIDIn(candidateIDs...),
	)
	if err != nil {
		return nil, err
	}
	remainingConversions, err := tx.PreviewConversion.Query().
		Where(entpreviewconversion.Or(
			entpreviewconversion.SourceStoredFileIDIn(candidateIDs...),
			entpreviewconversion.PreviewStoredFileIDIn(candidateIDs...),
		)).
		All(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	for _, conversion := range remainingConversions {
		usedIDs = append(usedIDs, conversion.SourceStoredFileID)
		if conversion.PreviewStoredFileID != nil {
			usedIDs = append(usedIDs, *conversion.PreviewStoredFileID)
		}
	}
	remainingResources, err := tx.WebDAVResource.Query().
		Where(entwebdavresource.StoredFileIDIn(candidateIDs...)).
		All(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	for _, resource := range remainingResources {
		usedIDs = append(usedIDs, *resource.StoredFileID)
	}
	var unusedIDs []int64
	for _, id := range candidateIDs {
		if !slices.Contains(usedIDs, id) {
			unusedIDs = append(unusedIDs, id)
		}
	}
	if len(unusedIDs) == 0 {
		return nil, nil
	}
	storedFiles, err := tx.StoredFile.Query().
		Where(entstoredfile.IDIn(unusedIDs...)).
		All(enttenantschema.WithUnfinishedUploads(ctxWithPrivacyBypass))
	if err != nil {
		log.Println(err)
		return nil, err
	}
	_, err = tx.StoredFile.Delete().
		Where(entstoredfile.IDIn(unusedIDs...)).
		Exec(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return storedFiles, nil
}

// queueObjects queues only objects in the storage of the organization. Objects in another bucket
// or location are not touched.
func (qq *PermanentFileDeletion) queueObjects(
	ctxWithPrivacyBypass context.Context,
	tx *enttenant.Tx,
	tenantPublicID string,
	storedFiles []*enttenant.StoredFile,
) error {
	if len(storedFiles) == 0 {
		return nil
	}
	if tenantPublicID == "." || !filenamex.IsAllowed(tenantPublicID) {
		log.Println("cannot clean up objects for an invalid tenant storage location")
		return nil
	}

	finalPath := pathx.S3StoragePrefix(tenantPublicID)
	temporaryPath := pathx.S3TemporaryStoragePrefix(tenantPublicID)
	var removals []*enttenant.ObjectRemovalCreate
	addObject := func(storagePath, filename, expectedPath string) {
		if !qq.IsOwnedObject(storagePath, filename, expectedPath) {
			return
		}
		removals = append(removals, tx.ObjectRemoval.Create().
			SetObjectName(path.Join(storagePath, filename)))
	}
	for _, storedFilex := range storedFiles {
		if !qq.IsConfiguredStorage(storedFilex) {
			continue
		}
		addObject(storedFilex.StoragePath, storedFilex.StorageFilename, finalPath)
		addObject(
			storedFilex.TemporaryStoragePath, storedFilex.TemporaryStorageFilename, temporaryPath,
		)
	}
	for batch := range slices.Chunk(removals, permanentDeletionBatchSize) {
		if err := tx.ObjectRemoval.CreateBulk(batch...).Exec(ctxWithPrivacyBypass); err != nil {
			log.Println(err)
			return err
		}
	}
	return nil
}

// IsOwnedObject reports whether the object is in the expected storage location of the organization.
func (qq *PermanentFileDeletion) IsOwnedObject(storagePath, filename, expectedPath string) bool {
	return storagePath == expectedPath && filename != "." && filenamex.IsAllowed(filename)
}

// IsConfiguredStorage reports whether the stored file is in the storage that is in use.
func (qq *PermanentFileDeletion) IsConfiguredStorage(storedFilex *enttenant.StoredFile) bool {
	return qq.fileSystem != nil && storedFilex.StorageType == storagetype.S3 &&
		(storedFilex.BucketName == "" || storedFilex.BucketName == qq.fileSystem.BucketName())
}

// RemoveQueuedObjects removes a batch of the queued objects from the storage. An object that cannot
// be removed stays in the queue for the next call.
//
// An object that a stored file still refers to is kept. The check needs no lock: new objects get
// random names, so no stored file can start to refer to a queued one.
func (qq *PermanentFileDeletion) RemoveQueuedObjects(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
) error {
	_, err := qq.RemoveQueuedObjectsAfter(ctx, tenantDB, 0)
	return err
}

// RemoveQueuedObjectsAfter processes one batch and returns the cursor for the
// next pass. Advance past failed removals too, then retry them on the next
// traversal. A zero cursor starts at the beginning of the queue.
func (qq *PermanentFileDeletion) RemoveQueuedObjectsAfter(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	afterID int64,
) (int64, error) {
	ctxWithPrivacyBypass := privacy.DecisionContext(ctx, privacy.Allow)
	removals, err := tenantDB.ReadOnlyConn.ObjectRemoval.Query().
		Where(objectremoval.IDGT(afterID)).
		Order(objectremoval.ByID()).
		Limit(objectRemovalBatchSize + 1).
		All(ctxWithPrivacyBypass)
	if err != nil {
		log.Println(err)
		return afterID, err
	}
	if len(removals) == 0 {
		return 0, nil
	}
	var nextID int64
	if len(removals) > objectRemovalBatchSize {
		removals = removals[:objectRemovalBatchSize]
		nextID = removals[len(removals)-1].ID
	}
	usedObjectNames, err := qq.usedObjectNames(ctxWithPrivacyBypass, tenantDB, removals)
	if err != nil {
		return afterID, err
	}

	var resultErr error
	for _, removal := range removals {
		if !usedObjectNames[removal.ObjectName] {
			err := qq.fileSystem.RemoveObjectCompletely(ctx, removal.ObjectName)
			if err != nil {
				log.Println(err)
				resultErr = errors.Join(resultErr, err)
				continue
			}
		}
		err := tenantDB.ReadWriteConn.ObjectRemoval.DeleteOneID(removal.ID).
			Exec(ctxWithPrivacyBypass)
		if err != nil && !enttenant.IsNotFound(err) {
			log.Println(err)
			resultErr = errors.Join(resultErr, err)
		}
	}
	return nextID, resultErr
}

// usedObjectNames returns the names of the queued objects that stored files refer to.
func (qq *PermanentFileDeletion) usedObjectNames(
	ctxWithPrivacyBypass context.Context,
	tenantDB *sqlx.TenantDB,
	removals []*enttenant.ObjectRemoval,
) (map[string]bool, error) {
	filenames := make([]string, 0, len(removals))
	for _, removal := range removals {
		filenames = append(filenames, path.Base(removal.ObjectName))
	}
	storedFiles, err := tenantDB.ReadOnlyConn.StoredFile.Query().
		Where(entstoredfile.Or(
			entstoredfile.StorageFilenameIn(filenames...),
			entstoredfile.TemporaryStorageFilenameIn(filenames...),
		)).
		All(enttenantschema.WithUnfinishedUploads(ctxWithPrivacyBypass))
	if err != nil {
		log.Println(err)
		return nil, err
	}

	objectNames := make(map[string]bool, 2*len(storedFiles))
	for _, storedFilex := range storedFiles {
		storedFilem := storedfilemodel.NewStoredFile(storedFilex)
		finalName, err := storedFilem.UnsafeFinalObjectNameWithPrefix()
		if err != nil {
			log.Println(err)
			return nil, err
		}
		temporaryName, err := storedFilem.UnsafeTempObjectNameWithPrefix()
		if err != nil {
			log.Println(err)
			return nil, err
		}
		objectNames[finalName] = true
		objectNames[temporaryName] = true
	}
	return objectNames, nil
}
