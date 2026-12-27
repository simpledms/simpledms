package auth

import (
	"net/url"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/util/httpx"
)

const ssoNoticeParam = "sso"

// SSONotice is the result of an SSO sign-in. The provider sends the browser back with a normal
// navigation, so the result is passed in the URL of the page that shows it.
type SSONotice string

const (
	SSONoticeTested              SSONotice = "tested"
	SSONoticeFailed              SSONotice = "failed"
	SSONoticeNotConfirmed        SSONotice = "not-confirmed"
	SSONoticeNotAvailable        SSONotice = "not-available"
	SSONoticeProviderUnavailable SSONotice = "provider-unavailable"
	SSONoticeNoAccount           SSONotice = "no-account"
	SSONoticeEmailUnverified     SSONotice = "email-unverified"
	SSONoticeAccountLinked       SSONotice = "account-linked"
	SSONoticeOtherAccount        SSONotice = "other-account"
	SSONoticeAdminNotAllowed     SSONotice = "admin-not-allowed"
	SSONoticeRateLimited         SSONotice = "rate-limited"
)

// URL adds the notice to the path of a page that calls AddSSONotice.
func (qq SSONotice) URL(path string) string {
	return path + "?" + url.Values{ssoNoticeParam: {string(qq)}}.Encode()
}

// PassOnSSONotice adds the notice of a request to the path of the page the request is redirected to.
func PassOnSSONotice(req *httpx.Request, path string) string {
	notice := SSONotice(req.URL.Query().Get(ssoNoticeParam))
	if notice.nilableSnackbar() == nil {
		return path
	}
	return notice.URL(path)
}

// AddSSONotice shows the result of an SSO sign-in that led to this page.
func AddSSONotice(rw httpx.ResponseWriter, req *httpx.Request) {
	snackbar := SSONotice(req.URL.Query().Get(ssoNoticeParam)).nilableSnackbar()
	if snackbar != nil {
		rw.AddRenderables(snackbar)
	}
}

// nilableSnackbar returns nil for a notice that does not exist, as the URL can contain any text.
func (qq SSONotice) nilableSnackbar() *widget.Snackbar {
	var snackbar *widget.Snackbar
	switch qq {
	case SSONoticeTested:
		return widget.NewSnackbarf("The SSO connection works.")
	case SSONoticeFailed:
		snackbar = widget.NewSnackbarf("SSO sign-in failed. Please try again.")
	case SSONoticeNotConfirmed:
		snackbar = widget.NewSnackbarf("Your identity provider did not confirm your sign-in. Please sign in again.")
	case SSONoticeNotAvailable:
		snackbar = widget.NewSnackbarf("SSO is not available for this organization.")
	case SSONoticeProviderUnavailable:
		snackbar = widget.NewSnackbarf("The identity provider could not be reached or its configuration is not valid.")
	case SSONoticeNoAccount:
		snackbar = widget.NewSnackbarf("Your organization has no SimpleDMS user with this email address. Please contact its owner.")
	case SSONoticeEmailUnverified:
		snackbar = widget.NewSnackbarf("The identity provider has not verified your email address.")
	case SSONoticeAccountLinked:
		snackbar = widget.NewSnackbarf("Your SimpleDMS user is linked to another user of the identity provider. Please contact the owner of your organization.")
	case SSONoticeOtherAccount:
		snackbar = widget.NewSnackbarf("You signed in at the identity provider as a different user.")
	case SSONoticeAdminNotAllowed:
		snackbar = widget.NewSnackbarf("This account cannot sign in with SSO. Please use your password or passkey.")
	case SSONoticeRateLimited:
		snackbar = widget.NewSnackbarf("Too many sign-in attempts. Please try again in a minute.")
	default:
		return nil
	}
	return snackbar.SetIsError(true)
}
