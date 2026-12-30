package documenttype

import (
	"log"
	"net/http"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/attribute"
	documenttypequery "github.com/simpledms/simpledms/db/enttenant/documenttype"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	"github.com/simpledms/simpledms/model/main/common/attributetype"
	"github.com/simpledms/simpledms/model/tenant/library"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/namex"
)

type DocumentType struct {
	Data *enttenant.DocumentType
}

func NewDocumentType(data *enttenant.DocumentType) *DocumentType {
	return &DocumentType{
		Data: data,
	}
}

func Create(
	ctx ctxx.Context,
	spaceID int64,
	name string,
) (*DocumentType, error) {
	name, err := namex.Normalize(name)
	if err != nil {
		return nil, err
	}
	if err := requireUnusedName(ctx, spaceID, 0, name); err != nil {
		return nil, err
	}
	documentTypex, err := ctx.SpaceCtx().TTx.DocumentType.
		Create().
		SetName(name).
		SetSpaceID(spaceID).
		Save(ctx)
	if err != nil {
		return nil, err
	}

	return NewDocumentType(documentTypex), nil
}

// requireUnusedName has no unique index as backup because Spaces created before this rule can
// contain repeated names. documentTypeID is zero for a new document type.
func requireUnusedName(
	ctx ctxx.Context,
	spaceID int64,
	documentTypeID int64,
	name string,
) error {
	isUsed, err := ctx.TenantCtx().TTx.DocumentType.Query().
		Where(
			documenttypequery.SpaceID(spaceID),
			documenttypequery.IDNEQ(documentTypeID),
			documenttypequery.Name(name),
		).
		Exist(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	if isUsed {
		return e.NewHTTPErrorf(
			http.StatusBadRequest, "Document type «%s» already exists.", name,
		)
	}
	return nil
}

func QueryByID(
	ctx ctxx.Context,
	spaceID int64,
	documentTypeID int64,
) (*DocumentType, error) {
	documentTypex, err := ctx.TenantCtx().TTx.DocumentType.Query().
		Where(
			documenttypequery.ID(documentTypeID),
			documenttypequery.SpaceID(spaceID),
		).
		Only(ctx)
	if err != nil {
		return nil, err
	}

	return NewDocumentType(documentTypex), nil
}

func (qq *DocumentType) Rename(ctx ctxx.Context, newName string) error {
	newName, err := namex.Normalize(newName)
	if err != nil {
		return err
	}
	if err := requireUnusedName(ctx, qq.Data.SpaceID, qq.Data.ID, newName); err != nil {
		return err
	}
	documentTypex, err := ctx.TenantCtx().TTx.DocumentType.
		UpdateOneID(qq.Data.ID).
		Where(documenttypequery.SpaceID(qq.Data.SpaceID)).
		SetName(newName).
		Save(ctx)
	if err != nil {
		return err
	}

	qq.Data = documentTypex

	return nil
}

// Delete removes the document type from all files, including files in the Trash. The files keep
// their tags and field values.
func (qq *DocumentType) Delete(ctx ctxx.Context) error {
	tx := ctx.TenantCtx().TTx
	if err := tx.File.Update().
		Where(file.DocumentTypeID(qq.Data.ID)).
		ClearDocumentTypeID().
		Exec(ctx); err != nil {
		log.Println(err)
		return err
	}
	if _, err := tx.Attribute.Delete().
		Where(attribute.DocumentTypeID(qq.Data.ID)).
		Exec(ctx); err != nil {
		log.Println(err)
		return err
	}
	return qq.DeleteUnused(ctx)
}

// DeleteUnused deletes the document type only if it has no attributes and no file uses it. Unlike
// Delete, it never changes files to force the deletion.
func (qq *DocumentType) DeleteUnused(ctx ctxx.Context) error {
	return ctx.TenantCtx().TTx.DocumentType.
		DeleteOneID(qq.Data.ID).
		Where(documenttypequery.SpaceID(qq.Data.SpaceID)).
		Exec(ctx)
}

func ImportFromLibrary(ctx ctxx.Context, templateKeys []string) error {
	service := library.NewService()
	if service.SpaceHasMetadata(ctx) {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Import is only available for Spaces without document types, tags, and fields.",
		)
	}

	if len(templateKeys) == 0 {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Please select at least one document type.")
	}

	return service.ImportBuiltinDocumentTypes(ctx, templateKeys)
}

func (qq *DocumentType) CreateTagAttribute(
	ctx ctxx.Context,
	name string,
	tagID int64,
	isNameGiving bool,
) (*enttenant.Attribute, error) {
	name, err := namex.Normalize(name)
	if err != nil {
		return nil, err
	}
	tagx, err := ctx.SpaceCtx().Space.QueryTags().Where(tag.ID(tagID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	if tagx.Type != tagtype.Group {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Attribute must reference a Tag group.")
	}
	exists, err := ctx.SpaceCtx().TTx.Attribute.Query().
		Where(
			attribute.DocumentTypeID(qq.Data.ID),
			attribute.TagID(tagID),
		).
		Exist(ctx)
	if err != nil {
		return nil, err
	}

	if exists {
		tagx, err := qq.Data.QuerySpace().QueryTags().Where(tag.ID(tagID)).Only(ctx)
		if err != nil {
			return nil, err
		}

		return nil, e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Tag group «%s» is already added to this document type.",
			tagx.Name,
		)
	}

	return ctx.TenantCtx().TTx.Attribute.Create().
		SetName(name).
		SetTagID(tagID).
		SetType(attributetype.Tag).
		SetIsNameGiving(isNameGiving).
		SetDocumentTypeID(qq.Data.ID).
		SetSpaceID(qq.Data.SpaceID).
		Save(ctx)
}

func (qq *DocumentType) CreatePropertyAttribute(
	ctx ctxx.Context,
	propertyID int64,
	isNameGiving bool,
) (*enttenant.Attribute, error) {
	if _, err := ctx.SpaceCtx().Space.QueryProperties().Where(property.ID(propertyID)).Only(ctx); err != nil {
		return nil, err
	}
	exists, err := ctx.SpaceCtx().TTx.Attribute.Query().
		Where(
			attribute.DocumentTypeID(qq.Data.ID),
			attribute.PropertyID(propertyID),
		).
		Exist(ctx)
	if err != nil {
		return nil, err
	}

	if exists {
		propertyx, err := qq.Data.QuerySpace().QueryProperties().Where(property.ID(propertyID)).Only(ctx)
		if err != nil {
			return nil, err
		}

		return nil, e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Field «%s» is already added to this document type.",
			propertyx.Name,
		)
	}

	return ctx.TenantCtx().TTx.Attribute.Create().
		SetType(attributetype.Field).
		SetDocumentTypeID(qq.Data.ID).
		SetPropertyID(propertyID).
		SetIsNameGiving(isNameGiving).
		SetSpaceID(qq.Data.SpaceID).
		Save(ctx)
}
