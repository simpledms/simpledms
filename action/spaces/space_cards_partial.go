package spaces

import (
	"slices"
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/collatex"
	"github.com/simpledms/simpledms/util/httpx"
)

// TODO SpacesCards or SpaceCardsPartial
type SpaceCardsPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewSpaceCardsPartial(infra *common.Infra, actions *Actions) *SpaceCardsPartial {
	config := actionx.NewConfig(
		actions.Route("space-cards-partial"),
		true,
	)
	return &SpaceCardsPartial{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *SpaceCardsPartial) Data() *SpaceCardsPartialData {
	return &SpaceCardsPartialData{}
}

func (qq *SpaceCardsPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	state := autil.StateX[SpaceCardsPartialState](rw, req)
	return qq.infra.Renderer().Render(
		rw,
		ctx,
		qq.Widget(ctx, state),
	)
}

func (qq *SpaceCardsPartial) Widget(ctx ctxx.Context, state *SpaceCardsPartialState) renderable.Renderable {
	searchQuery := strings.TrimSpace(state.SearchQuery)
	query := ctx.TenantCtx().TTx.Space.Query()
	if searchQuery != "" {
		query = query.Where(space.NameContainsFold(searchQuery))
	}
	spaces := query.AllX(ctx)
	compareNames := collatex.NewCompare(ctx.MainCtx().LanguageBCP47)
	slices.SortFunc(spaces, func(a, b *enttenant.Space) int { return compareNames(a.Name, b.Name) })

	var cards []*widget.Card
	for _, spacex := range spaces {
		cards = append(cards, qq.card(ctx, spacex, ctx.TenantCtx().Tenant.PublicID.String()))
	}

	htmxAttrs := widget.HTMXAttrs{
		HxTrigger: strings.Join([]string{
			event.SpaceCreated.Handler(),
			event.SpaceUpdated.Handler(),
			event.SpaceDeleted.Handler(),
			event.SearchQueryUpdated.HandlerWithModifier("delay:100ms"),
		}, ", "),
		HxPost:   qq.Endpoint(),
		HxTarget: "#" + qq.ID(),
		HxSwap:   "outerHTML",
	}

	if len(spaces) == 0 {
		// Organizations start without Spaces, see ADR organizations_start_without_spaces.
		if searchQuery == "" && ctx.TenantCtx().User.Role == tenantrole.Owner {
			cards = append(cards, qq.firstSpaceCard(ctx, ctx.TenantCtx().Tenant))
		} else {
			headline := widget.T("No Spaces available yet.")
			description := widget.T("An owner of your organization has to assign you to a Space.")
			if searchQuery != "" {
				headline = widget.T("No matches found.")
				description = nil
			}
			return &widget.Container{
				Widget: widget.Widget[widget.Container]{
					ID: qq.ID(),
				},
				Child: &widget.EmptyState{
					Icon:        widget.NewIcon("hub"),
					Headline:    headline,
					Description: description,
				},
				HTMXAttrs: htmxAttrs,
			}
		}
	}

	return &widget.Grid{
		Widget: widget.Widget[widget.Grid]{
			ID: qq.ID(),
		},
		Heading:   widget.H(widget.HeadingTypeTitleMd, widget.T("Spaces")),
		Children:  cards,
		HTMXAttrs: htmxAttrs,
	}
}

func (qq *SpaceCardsPartial) card(
	ctx ctxx.Context,
	spacex *enttenant.Space,
	tenantID string,
) *widget.Card {
	var actions []*widget.Button

	heading := widget.H(widget.HeadingTypeTitleLg, widget.Tu(spacex.Name))

	isActive := ctx.IsSpaceCtx() && ctx.SpaceCtx().Space.ID == spacex.ID
	if isActive {
		// TODO change layout of card when active
		// TODO seems never the case because in TenantCtx...
		actions = append(actions, &widget.Button{
			Label:     widget.T("Files"), // TODO or Selected or Active?
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: widget.HTMXAttrs{
				HxGet: route.BrowseRoot(tenantID, spacex.PublicID.String()),
			},
		})

		// TODO use icon to indicate instead?
		heading = widget.H(widget.HeadingTypeTitleLg, widget.Tf("%s (%s)", widget.Tu(spacex.Name).String(ctx), widget.T("active").String(ctx)))
	}

	var subhead *widget.Text
	// subhead = wx.T("Folder mode") // TODO rename to Hybrid mode?
	// subhead = wx.T("Default mode")

	return &widget.Card{
		Style:    widget.CardStyleFilled,
		Headline: heading,
		HTMXAttrs: widget.HTMXAttrs{
			HxGet: route.BrowseRoot(tenantID, spacex.PublicID.String()),
		},
		Subhead: subhead,
		// TODO Subhead:        wx.T("Show stats about user access (new manage button) and files (on view button)"),
		SupportingText: widget.Tu(spacex.Description),
		Actions:        actions,
		ContextMenu:    qq.actions.SpaceContextMenuPartial.LazyMenu(spacex),
	}
}

func (qq *SpaceCardsPartial) ID() string {
	return "spaceCards"
}

// firstSpaceCard is shown to owners of an organization without Spaces, which is how new
// organizations start. It explains what a Space is and opens the create dialog, either with
// a suggested name or empty.
func (qq *SpaceCardsPartial) firstSpaceCard(ctx ctxx.Context, tenantx *entmain.Tenant) *widget.Card {
	tenantID := tenantx.PublicID.String()
	createSpaceDialog := qq.actions.CreateSpaceDialog

	var suggestions []widget.IWidget
	for _, name := range firstSpaceNameSuggestions(ctx, tenantx.Name) {
		suggestions = append(suggestions, &widget.AssistChip{
			Label:     widget.Tu(name),
			HTMXAttrs: createSpaceDialog.ModalLinkAttrs(tenantID, createSpaceDialog.Data(name, "")),
		})
	}

	return &widget.Card{
		Style:    widget.CardStyleFilled,
		Headline: widget.H(widget.HeadingTypeTitleLg, widget.T("Create your first Space")),
		Subhead:  widget.T("Space"),
		SupportingText: widget.T("A Space keeps the documents of one area together, such as your " +
			"company, a department, or your private documents. Choose a suggested name or enter your own."),
		Content: &widget.ChipBar{Children: suggestions},
		Actions: []*widget.Button{{
			Label:     widget.T("Create Space"),
			StyleType: widget.ButtonStyleTypeTonal,
			HTMXAttrs: createSpaceDialog.ModalLinkAttrs(tenantID, createSpaceDialog.Data("", "")),
		}},
	}
}
