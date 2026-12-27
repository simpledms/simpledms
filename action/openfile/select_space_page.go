package openfile

import (
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/temporaryfile"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/ui/renderable"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/collatex"
	"github.com/simpledms/simpledms/util/httpx"
)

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
	return qq.layout(ctx, &widget.EmptyState{
		Icon:     widget.NewIcon("upload"),
		Headline: widget.T("Uploading files, please wait a moment."),
		Description: widget.T(
			"You can select a Space when the upload is finished. If nothing happens, open the files again.",
		),
	})
}

func (qq *SelectSpacePage) Widget(
	ctx ctxx.Context,
	uploadToken string,
	state *SelectSpacePageState,
) (renderable.Renderable, error) {
	// TODO redirect to inbox of space (preselect first file)

	// TODO autoselect space if just one?

	filenames, err := qq.filenames(ctx, uploadToken)
	if err != nil {
		return nil, err
	}
	if len(filenames) == 0 {
		return qq.layout(ctx, &widget.EmptyState{
			Icon:     widget.NewIcon("upload"),
			Headline: widget.T("The files are no longer available."),
			Description: widget.Tf(
				"Files are kept for %d minutes until you select a Space. Please open or share them again.",
				int(sharedUploadLifetime.Minutes()),
			),
		}), nil
	}

	var spaceItems []*widget.ListItem

	spacesByTenant, err := ctx.MainCtx().ReadOnlyAccountSpacesByTenant(ctx)
	if err != nil {
		return nil, err
	}

	// same order as the Space selector in the navigation rail
	compareNames := collatex.NewCompare(ctx.MainCtx().LanguageBCP47)
	tenants := slices.SortedFunc(maps.Keys(spacesByTenant), func(a, b *entmain.Tenant) int {
		return compareNames(a.Name, b.Name)
	})
	for _, tenantx := range tenants {
		spaces := slices.SortedFunc(
			slices.Values(spacesByTenant[tenantx]),
			func(a, b *enttenant.Space) int { return compareNames(a.Name, b.Name) },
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
		return qq.layout(ctx, &widget.EmptyState{
			Icon:     widget.NewIcon("workspaces"),
			Headline: widget.T("No Spaces available yet."),
			Description: widget.T(
				"Create a Space or ask an owner of your organization to assign you to one. Then open or share the files again.",
			),
		}), nil
	}

	files := &widget.ListItem{
		Type:     widget.ListItemTypeHelper,
		Headline: widget.Tu(strings.Join(filenames, ", ")),
		SupportingText: widget.Tf(
			"Select a Space within %d minutes.",
			int(sharedUploadLifetime.Minutes()),
		),
	}
	return qq.layout(ctx, &widget.List{
		Children: append([]*widget.ListItem{files}, spaceItems...),
	}), nil
}

// filenames returns the names of the files that are waiting for a Space, see ConsumeUploadsCmd.
func (qq *SelectSpacePage) filenames(ctx ctxx.Context, uploadToken string) ([]string, error) {
	filenames, err := ctx.MainCtx().MainTx.TemporaryFile.Query().
		Where(
			temporaryfile.OwnerID(ctx.MainCtx().Account.ID),
			temporaryfile.UploadToken(uploadToken),
			temporaryfile.ConvertedToStoredFileAtIsNil(),
			temporaryfile.ExpiresAtGT(time.Now()),
		).
		Order(temporaryfile.ByID()).
		Select(temporaryfile.FieldFilename).
		Strings(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	return filenames, nil
}

func (qq *SelectSpacePage) layout(ctx ctxx.Context, list widget.IWidget) *widget.MainLayout {
	return &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(ctx, qq.infra, "upload", nil),
		Content: &widget.ListDetailLayout{ // TODO implement a FullPageLayout instead
			AppBar: qq.appBar(ctx),
			List:   list,
		},
	}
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
