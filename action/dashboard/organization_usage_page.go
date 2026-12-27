package dashboard

import (
	"net/http"

	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/renderable"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/fileutil"
	"github.com/simpledms/simpledms/util/httpx"
)

// OrganizationUsagePage shows all members of an organization its storage use against the
// quota of its plan. The quota is enforced in SaaS mode only, thus the page exists only there.
type OrganizationUsagePage struct {
	acommon.Page
	infra *common.Infra
}

func NewOrganizationUsagePage(infra *common.Infra) *OrganizationUsagePage {
	return &OrganizationUsagePage{
		infra: infra,
	}
}

func (qq *OrganizationUsagePage) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	if !partial2.IsOrganizationUsageAvailable(qq.infra) {
		return e.NewHTTPErrorf(http.StatusNotFound, "The requested page was not found.")
	}

	content, err := qq.content(ctx)
	if err != nil {
		return err
	}
	return qq.Render(rw, req, ctx, qq.infra, "Usage", qq.layout(ctx, content))
}

func (qq *OrganizationUsagePage) layout(ctx ctxx.Context, content widget.IWidget) renderable.Renderable {
	return &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(
			ctx,
			qq.infra,
			partial2.TenantUsageNavigationRailValue(ctx.TenantCtx().TenantID),
			nil,
		),
		Content: &widget.DefaultLayout{
			AppBar: &widget.AppBar{
				Leading: &widget.Icon{
					Name: "data_usage",
				},
				LeadingAltMobile: partial2.NewNavigationRailToggle(),
				Title: &widget.AppBarTitle{
					Text: widget.T("Usage"),
				},
			},
			Content: &widget.Container{
				GapY:  true,
				Child: content,
			},
		},
	}
}

func (qq *OrganizationUsagePage) content(ctx ctxx.Context) (widget.IWidget, error) {
	usedBytes, limitBytes, err := qq.infra.FileSystem().TenantUsageBytes(ctx)
	if err != nil {
		return nil, err
	}

	remaining := &widget.Card{
		Style:    widget.CardStyleFilled,
		Headline: widget.H(widget.HeadingTypeTitleLg, widget.Tu(fileutil.FormatSize(max(0, limitBytes-usedBytes)))),
		Subhead:  widget.T("Storage remaining"),
	}
	// the same condition that rejects uploads, see StorageQuota.exceedsStorageLimit
	if usedBytes >= limitBytes {
		remaining.SupportingText = widget.T(
			"Uploads are not possible. Ask an owner of the organization for more storage.",
		)
		if ctx.TenantCtx().User.Role == tenantrole.Owner {
			remaining.SupportingText = widget.T(
				"Uploads are not possible. Permanently delete files or change the plan.",
			)
			remaining.Actions = []*widget.Button{{
				Label:     widget.T("Settings"),
				StyleType: widget.ButtonStyleTypeOutlined,
				HTMXAttrs: widget.HTMXAttrs{
					HxGet: route2.OrganizationSettings(ctx.TenantCtx().TenantID),
				},
			}}
		}
	}

	return []*widget.Grid{{
		Heading: widget.H(widget.HeadingTypeTitleMd, widget.T("Storage")),
		Children: []*widget.Card{
			{
				Style:    widget.CardStyleFilled,
				Headline: widget.H(widget.HeadingTypeTitleLg, widget.Tu(fileutil.FormatSize(usedBytes))),
				Subhead:  widget.T("Storage used"),
			},
			{
				Style:    widget.CardStyleFilled,
				Headline: widget.H(widget.HeadingTypeTitleLg, widget.Tu(fileutil.FormatSize(limitBytes))),
				Subhead:  widget.T("Storage quota"),
			},
			remaining,
		},
	}}, nil
}
