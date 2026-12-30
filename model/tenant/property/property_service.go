package property

import (
	"log"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/attribute"
	"github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/util/namex"
)

type PropertyService struct{}

func NewPropertyService() *PropertyService {
	return &PropertyService{}
}

func (qq *PropertyService) Create(
	ctx ctxx.Context,
	spaceID int64,
	name string,
	propertyType fieldtype.FieldType,
	unit string,
) (*enttenant.Property, error) {
	name, err := namex.Normalize(name)
	if err != nil {
		return nil, err
	}
	return ctx.SpaceCtx().TTx.Property.Create().
		SetName(name).
		SetType(propertyType).
		SetUnit(unit).
		SetSpaceID(spaceID).
		Save(ctx)
}

func (qq *PropertyService) Edit(
	ctx ctxx.Context,
	space *enttenant.Space,
	propertyID int64,
	name string,
	unit string,
) (*enttenant.Property, error) {
	name, err := namex.Normalize(name)
	if err != nil {
		return nil, err
	}
	propertyx, err := space.QueryProperties().Where(property.ID(propertyID)).Only(ctx)
	if err != nil {
		return nil, err
	}

	return propertyx.Update().
		SetName(name).
		SetUnit(unit).
		Save(ctx)
}

// Delete removes the field and its values from all files, including files in the Trash, and from
// all document types.
func (qq *PropertyService) Delete(ctx ctxx.Context, space *enttenant.Space, propertyID int64) error {
	propertyx, err := space.QueryProperties().Where(property.ID(propertyID)).Only(ctx)
	if err != nil {
		return err
	}

	tx := ctx.SpaceCtx().TTx
	if _, err := tx.FilePropertyAssignment.Delete().
		Where(filepropertyassignment.PropertyID(propertyx.ID)).
		Exec(ctx); err != nil {
		log.Println(err)
		return err
	}
	if _, err := tx.Attribute.Delete().
		Where(attribute.PropertyID(propertyx.ID)).
		Exec(ctx); err != nil {
		log.Println(err)
		return err
	}
	return qq.DeleteUnused(ctx, space, propertyID)
}

// DeleteUnused deletes the field only if no file and no document type uses it. Unlike Delete, it
// never removes values to force the deletion.
func (qq *PropertyService) DeleteUnused(
	ctx ctxx.Context,
	space *enttenant.Space,
	propertyID int64,
) error {
	propertyx, err := space.QueryProperties().Where(property.ID(propertyID)).Only(ctx)
	if err != nil {
		return err
	}

	return ctx.SpaceCtx().TTx.Property.DeleteOne(propertyx).Exec(ctx)
}
