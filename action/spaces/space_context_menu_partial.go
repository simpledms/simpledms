package spaces

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	spacemodel "github.com/simpledms/simpledms/model/tenant/space"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type SpaceContextMenuPartialData struct {
	SpaceID string `validate:"required"`
}

// SpaceContextMenuPartial renders the items of a Space card's context menu when it opens, so
// the organization page doesn't render a menu per Space.
type SpaceContextMenuPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewSpaceContextMenuPartial(infra *common.Infra, actions *Actions) *SpaceContextMenuPartial {
	return &SpaceContextMenuPartial{
		infra:   infra,
		actions: actions,
		Config:  actionx.NewConfig(actions.Route("space-context-menu-partial"), true),
	}
}

func (qq *SpaceContextMenuPartial) Data(spaceID string) *SpaceContextMenuPartialData {
	return &SpaceContextMenuPartialData{
		SpaceID: spaceID,
	}
}

func (qq *SpaceContextMenuPartial) LazyMenu(spacex *enttenant.Space) *widget.Menu {
	return &widget.Menu{
		LazyItems: &widget.HTMXAttrs{
			HxPost: qq.Endpoint(),
			HxVals: util.JSON(qq.Data(spacex.PublicID.String())),
		},
	}
}

func (qq *SpaceContextMenuPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[SpaceContextMenuPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	// the same query as the cards, thus limited to the Spaces the user can access
	spacex, err := ctx.TenantCtx().TTx.Space.Query().
		Where(space.PublicID(entx.NewCIText(data.SpaceID))).
		Only(ctx)
	if err != nil {
		if enttenant.IsNotFound(err) {
			return e.NewHTTPErrorf(http.StatusNotFound, "Space not found.")
		}
		log.Println(err)
		return err
	}

	menu := NewSpaceContextMenuWidget(qq.actions).Widget(ctx, spacemodel.NewSpace(spacex))
	return qq.infra.Renderer().Render(rw, ctx, autil.MenuItemRenderables(menu)...)
}
