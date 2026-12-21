package route

import (
	"fmt"
	"net/url"
)

// SSOReturnParam names the page to return to after the provider confirmed the user.
const SSOReturnParam = "return_to"

// The wildcard is not called tenant_id, because visitors have no access to the organization
// and the router would check it.
func OrganizationSignInPageRoute() string {
	return "/sso/{organization_id}"
}

// OrganizationSignInPage is the sign-in page of an organization with SSO. Users can bookmark it.
func OrganizationSignInPage(organizationID string) string {
	return fmt.Sprintf("/sso/%s", organizationID)
}

func SSOSignInRoute() string {
	return "GET /sso/{organization_id}/start"
}

// SSOSignIn starts the sign-in with the organization's provider.
func SSOSignIn(organizationID string) string {
	return fmt.Sprintf("/sso/%s/start", organizationID)
}

// SSOSessionCheck lets the provider confirm a signed-in user and returns to the given path.
func SSOSessionCheck(organizationID, returnPath string) string {
	return SSOSignIn(organizationID) + "?" + url.Values{SSOReturnParam: {returnPath}}.Encode()
}

func SSOCallbackRoute() string {
	return "GET /sso/{organization_id}/callback"
}

// SSOCallback is the redirect URI an organization registers at its provider.
func SSOCallback(organizationID string) string {
	return fmt.Sprintf("/sso/%s/callback", organizationID)
}
