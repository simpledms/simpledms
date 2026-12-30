package server

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/simpledms/simpledms/ui/uix/route"
)

// The browser finds the element to focus or to update by its ID, and a button inside a link is two
// stops with the Tab key.
func TestPagesHaveUniqueIDsAndNoButtonsInsideLinks(t *testing.T) {
	h := newActionTestHarness(t)
	f := newMCPFixtureWithWrites(t, h, "page-markup")
	h.router.RegisterPage(route.BrowseRoute(false), h.actions.Browse.BrowsePage.Handler)
	h.router.RegisterPage(
		route.BrowseRouteWithSelection(), h.actions.Browse.BrowseWithSelectionPage.Handler,
	)
	h.router.RegisterPage(route.InboxRoute(false, false), h.actions.Inbox.InboxRootPage.Handler)
	h.router.RegisterPage(
		route.InboxRoute(true, false), h.actions.Inbox.InboxWithSelectionPage.Handler,
	)
	h.router.RegisterPage(route.SpacesRoute(), h.actions.Dashboard.OrganizationPage.Handler)

	tenantID := f.tenant.PublicID.String()
	for name, pageURL := range map[string]string{
		"Spaces":     route.SpacesRoot(tenantID),
		"files":      route.BrowseRoot(tenantID, f.spaceID),
		"file":       route.BrowseFile(tenantID, f.spaceID, f.rootID, f.fileID),
		"inbox":      route.InboxRoot(tenantID, f.spaceID),
		"inbox file": route.Inbox(tenantID, f.spaceID, f.fileID),
	} {
		t.Run(name, func(t *testing.T) {
			page := f.get(pageURL)
			document, err := html.Parse(strings.NewReader(page))
			if err != nil {
				t.Fatal(err)
			}

			var ids []string
			for element := range document.Descendants() {
				for _, attribute := range element.Attr {
					if attribute.Key == "id" {
						ids = append(ids, attribute.Val)
					}
				}
				if element.Data != "button" {
					continue
				}
				for ancestor := range element.Ancestors() {
					if ancestor.Data == "a" {
						t.Errorf("button inside a link: %v", element.Attr)
					}
				}
			}
			if !slices.Contains(ids, "navigationRailActionExpanded") {
				t.Fatalf("page has no navigation: %.300s", page)
			}

			slices.Sort(ids)
			for index, id := range ids {
				if index > 0 && ids[index-1] == id {
					t.Errorf("ID %q is used more than once", id)
				}
			}
		})
	}
}
