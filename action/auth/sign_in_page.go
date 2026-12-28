package auth

import (
	"html/template"
	"net"
	"strings"

	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type SignInPage struct {
	acommon.Page
	infra   *common.Infra
	actions *Actions
}

func NewSignInPage(infra *common.Infra, actions *Actions) *SignInPage {
	return &SignInPage{
		infra:   infra,
		actions: actions,
	}
}

func (qq *SignInPage) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	qq.AddInsecureConnectionWarning(rw, req)
	AddSSONotice(rw, req)

	return qq.Render(rw, req, ctx, qq.infra, "Sign in", qq.Widget(ctx))
}

// AddInsecureConnectionWarning warns that signing in fails without HTTPS, except on localhost
// or when insecure cookies are allowed. simpledms-saas calls it from its own sign-in page.
func (qq *SignInPage) AddInsecureConnectionWarning(rw httpx.ResponseWriter, req *httpx.Request) {
	hostname := req.Host
	if host, _, err := net.SplitHostPort(req.Host); err == nil {
		// err check is necessary because net.SplitHostPort returns an error
		// if req.Host does not contain a port
		hostname = host
	}
	isSafeRequest := hostname == "localhost" || req.TLS != nil ||
		strings.EqualFold(req.URL.Scheme, "https")
	if !isSafeRequest && !qq.infra.SystemConfig().AllowInsecureCookies() {
		rw.AddRenderables(widget.NewSnackbarf("Sign in only works over HTTPS or on localhost.").
			SetIsError(true).
			SetCustomAutoDismissTimeoutInMs(100000),
		)
	}
}

func (qq *SignInPage) Widget(ctx ctxx.Context) *widget.NarrowLayout {
	// TODO link impressum

	var children []widget.IWidget

	children = append(children,
		widget.H(widget.HeadingTypeHeadlineMd, widget.Tuf("%s", widget.T("Sign in [subject]").String(ctx))),
		qq.actions.SignInCmd.Form(
			ctx,
			qq.actions.SignInCmd.Data("", ""),
			actionx.ResponseWrapperNone,
			widget.T("Sign in"),
			"",
		),
		&widget.Button{
			Label:     widget.T("Sign in with passkey"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: widget.HTMXAttrs{
				HxOn: &widget.HxOn{
					Event:   "click",
					Handler: template.JS("window.simpledmsPasskeySignIn(event)"),
				},
			},
		},
		&widget.Button{
			Label:     widget.T("Sign in with SSO"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: withEnteredEmail(
				qq.actions.SSOSignInCmd.ModalLinkAttrs(qq.actions.SSOSignInCmd.Data(""), ""),
			),
		},
		&widget.Link{
			HTMXAttrs: withEnteredEmail(
				qq.actions.ResetPasswordCmd.ModalLinkAttrs(qq.actions.ResetPasswordCmd.Data(""), ""),
			),
			Child: widget.T("Forgot password?"),
		},
		&widget.Link{
			HTMXAttrs: withEnteredEmail(
				qq.actions.PasskeyRecoverySignInCmd.ModalLinkAttrs(
					qq.actions.PasskeyRecoverySignInCmd.Data("", ""),
					"",
				),
			),
			Child: widget.T("Use backup code"),
		},
	)

	column := &widget.Column{
		GapYSize:         widget.Gap4,
		NoOverflowHidden: true,
		Children:         children,
	}

	return &widget.NarrowLayout{
		Content: column,
		AppBar:  signInAppBar(),
		Navigation: partial2.NewNavigationRail(
			ctx,
			qq.infra,
			"sign-in",
			nil,
		),
		WithPoweredBy: !qq.infra.SystemConfig().CommercialLicenseEnabled(),
	}
}

// withEnteredEmail presets a dialog with the email entered in the sign-in form above its control.
func withEnteredEmail(attrs widget.HTMXAttrs) widget.HTMXAttrs {
	attrs.HxVals = "" // would override the included field
	attrs.HxInclude = "previous [name='Email']"
	return attrs
}

func signInAppBar() *widget.AppBar {
	return &widget.AppBar{
		Leading:          &widget.Icon{Name: "folder_open"},
		LeadingAltMobile: partial2.NewNavigationRailToggle(),
		Title:            &widget.AppBarTitle{Text: widget.Tu("SimpleDMS")},
		Actions:          []widget.IWidget{},
	}
}
