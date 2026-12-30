package space

import (
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	"github.com/simpledms/simpledms/model/tenant/library"
	"github.com/simpledms/simpledms/util/namex"
)

func Create(
	ctx ctxx.Context,
	name string,
	description string,
	addMeAsSpaceOwner bool,
	libraryTemplateKeys []string,
) (*enttenant.Space, error) {
	name, err := namex.Normalize(name)
	if err != nil {
		return nil, err
	}
	isDefault := false

	spacex, err := ctx.TenantCtx().TTx.Space.Create().
		SetName(name).
		SetDescription(description).
		SetIsFolderMode(true).
		Save(ctx)
	if err != nil {
		return nil, err
	}

	spaceCtx := ctxx.NewSpaceContext(ctx.TenantCtx(), spacex)

	if addMeAsSpaceOwner {
		_, err = ctx.TenantCtx().TTx.SpaceUserAssignment.
			Create().
			SetSpaceID(spacex.ID).
			SetUserID(ctx.TenantCtx().User.ID).
			SetRole(spacerole.Owner).
			SetIsDefault(isDefault).
			Save(spaceCtx)
		if err != nil {
			return nil, err
		}
	}

	_, err = ctx.TenantCtx().TTx.File.Create().
		SetName(name).
		SetIsDirectory(true).
		SetIndexedAt(time.Now()).
		SetModifiedAt(time.Now()).
		SetSpaceID(spacex.ID).
		SetIsRootDir(true).
		Save(spaceCtx)
	if err != nil {
		return nil, err
	}

	if len(libraryTemplateKeys) > 0 {
		service := library.NewService()
		err = service.ImportBuiltinDocumentTypes(spaceCtx, libraryTemplateKeys)
		if err != nil {
			return nil, err
		}
	}

	return spacex, nil
}
