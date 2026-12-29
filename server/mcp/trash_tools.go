package mcp

import (
	"context"
	"errors"
	"net/http"

	"entgo.io/ent/dialect/sql"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	trashmodel "github.com/simpledms/simpledms/model/tenant/trash"
	"github.com/simpledms/simpledms/util/e"
)

// trashTools exposes the Trash of the Space.
type trashTools struct {
	infra *common.Infra
}

func newTrashTools(infra *common.Infra) *trashTools {
	return &trashTools{infra: infra}
}

func (qq *trashTools) service() *trashmodel.TrashService {
	return trashmodel.NewTrashService(qq.infra.FileSystem().PermanentFileDeletion())
}

func (qq *trashTools) listTrash(
	_ context.Context, ctx *ctxx.SpaceContext, _ *entmain.MCPCredential, input TrashInput,
) (TrashData, error) {
	result := TrashData{
		Files:                    []TrashedFileData{},
		PermanentDeletionAllowed: trashmodel.IsPermanentDeletionAllowed(ctx.Tenant),
	}
	limit, err := pageLimit(input.Offset, input.Limit)
	if err != nil {
		return result, err
	}
	files, err := ctx.Space.QueryFiles().
		Where(file.IsDirectory(false), file.DeletedAtNotNil()).
		WithDeleter().
		Order(file.ByDeletedAt(sql.OrderDesc()), file.ByID(sql.OrderDesc())).
		Offset(input.Offset).
		Limit(limit + 1).
		All(schema.SkipSoftDelete(ctx))
	if err != nil {
		return result, err
	}
	files, result.HasMore, result.NextOffset = trimPage(files, input.Offset, limit)
	for _, filex := range files {
		result.Files = append(result.Files, TrashedFileData{
			FileID:    filex.PublicID.String(),
			Name:      filex.Name,
			DeletedAt: filex.DeletedAt,
			DeletedBy: nilableNoteActorProjection(filex.Edges.Deleter),
		})
	}
	return result, nil
}

func (qq *trashTools) deleteFilePermanently(
	_ context.Context, ctx *ctxx.SpaceContext, _ *entmain.MCPCredential, input FileInput,
) (FileDeletionData, error) {
	if err := nilableReferenceError(input.FileID, "File ID"); err != nil {
		return FileDeletionData{}, err
	}
	filex, err := qq.service().DeleteFile(ctx, input.FileID)
	if err != nil {
		return FileDeletionData{}, trashError(err)
	}
	return FileDeletionData{
		FileID:  filex.PublicID.String(),
		Name:    filex.Name,
		Deleted: true,
	}, nil
}

func (qq *trashTools) emptyTrash(
	_ context.Context, ctx *ctxx.SpaceContext, _ *entmain.MCPCredential, _ struct{},
) (EmptyTrashData, error) {
	if err := qq.service().Empty(ctx); err != nil {
		return EmptyTrashData{}, trashError(err)
	}
	return EmptyTrashData{Emptied: true}, nil
}

func trashError(err error) error {
	switch {
	case errors.Is(err, trashmodel.ErrPermanentDeletionNotAllowed):
		return e.NewHTTPErrorf(
			http.StatusForbidden,
			"Your organization does not allow deleting files permanently.",
		)
	case errors.Is(err, trashmodel.ErrFileNotInTrash):
		return e.NewHTTPErrorf(http.StatusNotFound, "The file is not in the Trash anymore.")
	}
	return err
}
