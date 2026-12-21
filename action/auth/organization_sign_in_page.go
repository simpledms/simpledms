package auth

import (
	"errors"
	"log"
	"net/http"

	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/sso"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/httpx"
)

// OrganizationSignInPage is the sign-in page of one organization with SSO. Anybody can create an
// organization in SaaS mode, so the page shows nothing of it but the name.
type OrganizationSignInPage struct {
	acommon.Page
	infra             *common.Infra
	connectionService *sso.ConnectionService
}

func NewOrganizationSignInPage(
	infra *common.Infra,
	connectionService *sso.ConnectionService,
) *OrganizationSignInPage {
	return &OrganizationSignInPage{
		infra:             infra,
		connectionService: connectionService,
	}
}

func (qq *OrganizationSignInPage) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	layout, err := qq.Widget(ctx, req.PathValue("organization_id"))
	if err != nil {
		return qq.HandleError(rw, req, err)
	}
	AddSSONotice(rw, req)
	return qq.Render(rw, req, ctx, qq.infra, "Sign in", layout)
}

// HandleError leads to the shared sign-in page if the organization has no usable connection.
func (qq *OrganizationSignInPage) HandleError(rw httpx.ResponseWriter, req *httpx.Request, err error) error {
	if !errors.Is(err, sso.ErrNotConfigured) {
		return err
	}
	http.Redirect(rw, req.Request, SSONoticeNotAvailable.URL("/"), http.StatusSeeOther)
	return nil
}

// Widget returns sso.ErrNotConfigured if visitors cannot use the organization's connection.
func (qq *OrganizationSignInPage) Widget(ctx ctxx.Context, organizationID string) (*widget.NarrowLayout, error) {
	connection, err := qq.connectionService.ByOrganizationID(ctx, ctx.VisitorCtx().MainTx, organizationID)
	if err != nil {
		return nil, err
	}
	if connection.VerifiedAt == nil {
		return nil, sso.ErrNotConfigured
	}
	tenantx, err := connection.QueryTenant().Only(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return &widget.NarrowLayout{
		Content: &widget.Column{
			GapYSize:         widget.Gap4,
			NoOverflowHidden: true,
			Children: []widget.IWidget{
				widget.Hf(widget.HeadingTypeHeadlineMd, "Sign in to «%s»", tenantx.Name),
				&widget.Link{
					Href: route.SSOSignIn(organizationID),
					// The provider's page cannot be loaded by HTMX.
					HTMXAttrs: widget.HTMXAttrs{HxBoost: "false"},
					Child: &widget.Button{
						Label:     widget.T("Sign in with SSO"),
						StyleType: widget.ButtonStyleTypeTonal,
					},
				},
				&widget.Link{
					Href:  "/",
					Child: widget.T("Other ways to sign in"),
				},
			},
		},
		AppBar:        signInAppBar(),
		Navigation:    partial2.NewNavigationRail(ctx, qq.infra, "sign-in", nil),
		WithPoweredBy: !qq.infra.SystemConfig().CommercialLicenseEnabled(),
	}, nil
}
