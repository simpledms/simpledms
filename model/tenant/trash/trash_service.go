package trash

import (
	"errors"
	"log"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
)

var (
	ErrPermanentDeletionNotAllowed = errors.New("organization does not allow permanent deletion")
	ErrFileNotInTrash              = errors.New("file is not in the trash")
)

// TrashService permanently deletes files in the Trash of the current Space.
type TrashService struct {
	fileDeletion *filesystem.PermanentFileDeletion
}

func NewTrashService(fileDeletion *filesystem.PermanentFileDeletion) *TrashService {
	return &TrashService{
		fileDeletion: fileDeletion,
	}
}

// IsPermanentDeletionAllowed reports whether the organization lets its users delete files in the
// Trash permanently.
func IsPermanentDeletionAllowed(tenantx *entmain.Tenant) bool {
	return tenantx.PermanentDeletionDisabledAt == nil
}

// DeleteFile permanently deletes a file in the Trash with all its versions and returns it.
func (qq *TrashService) DeleteFile(
	ctx *ctxx.SpaceContext,
	filePublicID string,
) (*enttenant.File, error) {
	if err := qq.ensurePermanentDeletionAllowed(ctx); err != nil {
		return nil, err
	}
	filex, err := ctx.Space.QueryFiles().
		Where(
			file.PublicID(entx.NewCIText(filePublicID)),
			file.IsDirectory(false),
			file.DeletedAtNotNil(),
		).
		Only(schema.SkipSoftDelete(ctx))
	if err != nil {
		if enttenant.IsNotFound(err) {
			return nil, ErrFileNotInTrash
		}
		log.Println(err)
		return nil, err
	}
	return filex, qq.deleteFiles(ctx, []int64{filex.ID})
}

// Empty permanently deletes all files in the Trash. It also removes the deleted folders, which the
// Trash does not show.
func (qq *TrashService) Empty(ctx *ctxx.SpaceContext) error {
	if err := qq.ensurePermanentDeletionAllowed(ctx); err != nil {
		return err
	}
	fileIDs, err := ctx.Space.QueryFiles().
		Where(file.IsDirectory(false), file.DeletedAtNotNil()).
		IDs(schema.SkipSoftDelete(ctx))
	if err != nil {
		log.Println(err)
		return err
	}
	if err := qq.deleteFiles(ctx, fileIDs); err != nil {
		return err
	}

	// A folder can only be deleted after the folders in it.
	for {
		folderIDs, err := ctx.Space.QueryFiles().
			Where(
				file.IsDirectory(true),
				file.DeletedAtNotNil(),
				file.Not(file.HasChildren()),
			).
			IDs(schema.SkipSoftDelete(ctx))
		if err != nil {
			log.Println(err)
			return err
		}
		if len(folderIDs) == 0 {
			return nil
		}
		if err := qq.deleteFiles(ctx, folderIDs); err != nil {
			return err
		}
	}
}

func (qq *TrashService) ensurePermanentDeletionAllowed(ctx *ctxx.SpaceContext) error {
	if !IsPermanentDeletionAllowed(ctx.Tenant) {
		return ErrPermanentDeletionNotAllowed
	}
	return nil
}

func (qq *TrashService) deleteFiles(ctx *ctxx.SpaceContext, fileIDs []int64) error {
	return qq.fileDeletion.UnsafeDeleteFiles(ctx, ctx.TTx, ctx.TenantID, fileIDs)
}
