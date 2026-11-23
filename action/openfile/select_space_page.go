package openfile

import (
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"

	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/ui/renderable"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/httpx"
)

type SelectSpacePageState struct {
	// Cmd string
}

type SelectSpacePage struct {
	acommon.Page
	infra   *common.Infra
	actions *Actions
	// cache     *cache.Cache
	tenantDBs *tenantdbs.TenantDBs
}

func NewSelectSpacePage(
	infra *common.Infra,
	actions *Actions,
	// cachex *cache.Cache,
	tenantDBs *tenantdbs.TenantDBs,
) *SelectSpacePage {
	return &SelectSpacePage{
		infra:   infra,
		actions: actions,
		// cache:     cachex,
		tenantDBs: tenantDBs,
	}
}

func (qq *SelectSpacePage) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	state := autil.StateX[SelectSpacePageState](rw, req)

	token := req.PathValue("upload_token")
	if token == "" {
		return qq.Render(rw, req, ctx, qq.infra, "Upload", qq.WaitWidget(ctx, token, state))
		// return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid token.")
	}

	widget, err := qq.Widget(ctx, token, state)
	if err != nil {
		log.Println(err)
		return err
	}

	return qq.Render(rw, req, ctx, qq.infra, "Upload", widget)
}

func (qq *SelectSpacePage) WaitWidget(ctx ctxx.Context, uploadToken string, state *SelectSpacePageState) renderable.Renderable {
	fabs := []*widget.FloatingActionButton{}

	// TODO make clear if nothing happens, if there are no files...
	return &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(ctx, qq.infra, "upload", fabs),
		Content: &widget.ListDetailLayout{ // TODO implement a FullPageLayout instead
			AppBar: qq.appBar(ctx),
			List: []widget.IWidget{
				&widget.EmptyState{
					Icon:        widget.NewIcon("upload"),
					Headline:    widget.T("Uploading files, please wait a moment."),
					Description: widget.T("The page will be refreshed automatically once the upload is finished."),
				},
			},
		},
	}
}

func (qq *SelectSpacePage) Widget(
	ctx ctxx.Context,
	uploadToken string,
	state *SelectSpacePageState,
) (renderable.Renderable, error) {
	// TODO show files or just stats (number of files and total size)?
	// TODO redirect to inbox of space (preselect first file)

	// TODO autoselect space if just one?

	var spaceItems []*widget.ListItem

	spacesByTenant, err := ctx.MainCtx().ReadOnlyAccountSpacesByTenant(ctx)
	if err != nil {
		return nil, err
	}

	// same order as the Space selector in the navigation rail
	tenants := slices.SortedFunc(maps.Keys(spacesByTenant), func(a, b *entmain.Tenant) int {
		return strings.Compare(a.Name, b.Name)
	})
	for _, tenantx := range tenants {
		spaces := slices.SortedFunc(
			slices.Values(spacesByTenant[tenantx]),
			func(a, b *enttenant.Space) int { return strings.Compare(a.Name, b.Name) },
		)
		for _, spacex := range spaces {
			spaceItems = append(spaceItems, &widget.ListItem{
				Headline:       widget.Tu(spacex.Name),
				SupportingText: widget.Tu(tenantx.Name),
				HTMXAttrs: widget.HTMXAttrs{
					// Explicit route context uses the router's ordinary tenant/Space authorization.
					HxPost: fmt.Sprintf("/-/org/%s/space/%s/inbox/consume-uploads",
						tenantx.PublicID, spacex.PublicID),
					HxVals: util.JSON(map[string]string{"UploadToken": uploadToken}),
					HxSwap: "none",
				},
			})
		}
	}
	// organizations are named only beside their Spaces, so the message is shown once
	if len(spaceItems) == 0 {
		spaceItems = append(spaceItems, &widget.ListItem{
			Type:           widget.ListItemTypeHelper,
			Headline:       widget.T("No Spaces available yet."),
			SupportingText: widget.T("Please try again once you created a Space or were invited to join one."),
		})
	}

	var fabs []*widget.FloatingActionButton

	mainLayout := &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(ctx, qq.infra, "upload", fabs),
		Content: &widget.ListDetailLayout{
			AppBar: qq.appBar(ctx),
			List: &widget.List{
				Children: spaceItems,
			},
		},
	}

	return mainLayout, nil
}

func (qq *SelectSpacePage) appBar(ctx ctxx.Context) *widget.AppBar {
	return &widget.AppBar{
		Leading: &widget.Icon{
			Name: "upload", // TODO hub or upload?
		},
		LeadingAltMobile: partial2.NewNavigationRailToggle(),
		Title: &widget.AppBarTitle{
			Text: widget.T("Select Space"),
		},
		Actions: []widget.IWidget{},
	}
}
