package tagging

import (
	"log"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/attribute"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	"github.com/simpledms/simpledms/db/enttenant/tagassignment"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
)

type EntTagRepository struct{}

func NewEntTagRepository() *EntTagRepository {
	return &EntTagRepository{}
}

func (qq *EntTagRepository) AssignTagToFile(ctx ctxx.Context, fileID int64, tagID int64, spaceID int64) error {
	_, err := ctx.TenantCtx().TTx.TagAssignment.Create().
		SetFileID(fileID).
		SetTagID(tagID).
		SetSpaceID(spaceID).
		Save(ctx)

	return err
}

func (qq *EntTagRepository) UnassignTagFromFileInSpace(
	ctx ctxx.Context,
	fileID int64,
	tagID int64,
	spaceID int64,
) error {
	_, err := ctx.TenantCtx().TTx.TagAssignment.Delete().
		Where(
			tagassignment.FileID(fileID),
			tagassignment.TagID(tagID),
			tagassignment.SpaceID(spaceID),
		).
		Exec(ctx)

	return err
}

func (qq *EntTagRepository) SubTagWithChildren(ctx ctxx.Context, subTagID int64) (*enttenant.Tag, error) {
	return ctx.TenantCtx().TTx.Tag.Query().
		WithChildren(func(query *enttenant.TagQuery) {
			query.Order(tag.ByName())
			query.Where(tag.TypeNEQ(tagtype.Super))
		}).
		Where(tag.ID(subTagID)).
		Only(ctx)
}

func (qq *EntTagRepository) CreateTag(
	ctx ctxx.Context,
	spaceID int64,
	groupTagID int64,
	name string,
	typex tagtype.TagType,
) (*enttenant.Tag, error) {
	tagCreate := ctx.TenantCtx().TTx.Tag.Create().
		SetName(name).
		SetType(typex).
		SetSpaceID(spaceID)

	if groupTagID != 0 {
		tagCreate.SetGroupID(groupTagID)
	}

	return tagCreate.Save(ctx)
}

func (qq *EntTagRepository) UpdateTagName(ctx ctxx.Context, tagID int64, name string) (*enttenant.Tag, error) {
	return ctx.TenantCtx().TTx.Tag.UpdateOneID(tagID).SetName(name).Save(ctx)
}

func (qq *EntTagRepository) DeleteTag(ctx ctxx.Context, tagID int64) error {
	// Delete the join rows directly: traversing Files would omit assignments in Trash.
	if _, err := ctx.TenantCtx().TTx.TagAssignment.Delete().
		Where(tagassignment.TagID(tagID)).Exec(ctx); err != nil {
		log.Printf("remove deleted Tag assignments: %v", err)
		return err
	}
	err := ctx.TenantCtx().TTx.Tag.DeleteOneID(tagID).Exec(ctx)
	if err != nil {
		log.Printf("delete Tag: %v", err)
	}
	return err
}

// DeleteGroupContent deletes the Tags of the group and its use in document types.
func (qq *EntTagRepository) DeleteGroupContent(ctx ctxx.Context, groupTagID int64) error {
	tx := ctx.TenantCtx().TTx
	if _, err := tx.Attribute.Delete().
		Where(attribute.TagID(groupTagID)).
		Exec(ctx); err != nil {
		log.Printf("remove deleted Tag group from document types: %v", err)
		return err
	}
	tagIDs, err := tx.Tag.Query().Where(tag.GroupID(groupTagID)).IDs(ctx)
	if err != nil {
		log.Printf("query Tags of deleted group: %v", err)
		return err
	}
	for _, tagID := range tagIDs {
		if err := qq.DeleteTag(ctx, tagID); err != nil {
			return err
		}
	}
	return nil
}

// GroupIsInUse reports whether the group contains Tags or a document type uses it.
func (qq *EntTagRepository) GroupIsInUse(ctx ctxx.Context, groupTagID int64) (bool, error) {
	tx := ctx.TenantCtx().TTx
	hasTags, err := tx.Tag.Query().Where(tag.GroupID(groupTagID)).Exist(ctx)
	if err != nil || hasTags {
		return hasTags, err
	}
	return tx.Attribute.Query().Where(attribute.TagID(groupTagID)).Exist(ctx)
}

func (qq *EntTagRepository) TagByID(ctx ctxx.Context, tagID int64) (*enttenant.Tag, error) {
	return ctx.TenantCtx().TTx.Tag.Get(ctx, tagID)
}

func (qq *EntTagRepository) FileByID(ctx ctxx.Context, fileID int64) (*enttenant.File, error) {
	return ctx.TenantCtx().TTx.File.Get(ctx, fileID)
}

// TagHasAssignments includes assignments of files in Trash, like DeleteTag.
func (qq *EntTagRepository) TagHasAssignments(ctx ctxx.Context, tagID int64) (bool, error) {
	return ctx.TenantCtx().TTx.TagAssignment.Query().
		Where(tagassignment.TagID(tagID)).
		Exist(ctx)
}

// IsSubTag reports whether a composed Tag contains the Tag.
func (qq *EntTagRepository) IsSubTag(ctx ctxx.Context, tagID int64) (bool, error) {
	return ctx.TenantCtx().TTx.Tag.Query().
		Where(tag.ID(tagID), tag.HasSuperTags()).
		Exist(ctx)
}

func (qq *EntTagRepository) FileHasTagAssignment(ctx ctxx.Context, fileID int64, tagID int64) (bool, error) {
	return ctx.TenantCtx().TTx.TagAssignment.Query().
		Where(
			tagassignment.FileID(fileID),
			tagassignment.TagID(tagID),
		).
		Exist(ctx)
}

func (qq *EntTagRepository) ClearTagGroup(ctx ctxx.Context, tagID int64) error {
	_, err := ctx.TenantCtx().TTx.Tag.UpdateOneID(tagID).ClearGroupID().Save(ctx)

	return err
}

func (qq *EntTagRepository) SetTagGroup(ctx ctxx.Context, tagID int64, groupTagID int64) error {
	_, err := ctx.TenantCtx().TTx.Tag.UpdateOneID(tagID).SetGroupID(groupTagID).Save(ctx)

	return err
}

func (qq *EntTagRepository) AddSubTag(ctx ctxx.Context, superTagID int64, subTagID int64) (*enttenant.Tag, error) {
	return ctx.TenantCtx().TTx.Tag.
		UpdateOneID(superTagID).
		AddSubTagIDs(subTagID).
		Save(ctx)
}

func (qq *EntTagRepository) RemoveSubTag(ctx ctxx.Context, superTagID int64, subTagID int64) (*enttenant.Tag, error) {
	return ctx.TenantCtx().TTx.Tag.
		UpdateOneID(superTagID).
		RemoveSubTagIDs(subTagID).
		Save(ctx)
}

func (qq *EntTagRepository) GroupTags(ctx ctxx.Context) ([]*enttenant.Tag, error) {
	return ctx.TenantCtx().TTx.Tag.Query().Where(tag.TypeEQ(tagtype.Group)).All(ctx)
}
