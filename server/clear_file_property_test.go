package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	"github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/ui/uix/route"
)

func TestClearingFieldRemovesItsValueInsteadOfSavingZero(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "clear-field")
	currentURL := route.Inbox(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.fileID)

	for _, tc := range []struct {
		name      string
		fieldType fieldtype.FieldType
		input     string
		value     string
	}{
		{"Quantity", fieldtype.Number, "NumberValue", "3"},
		{"Amount", fieldtype.Money, "MoneyValue", "12.50"},
		{"Due date", fieldtype.Date, "DateValue", "2026-12-31"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var propertyID int64
			if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
				_ *entmain.Tx, _ *enttenant.Tx, tc2 *ctxx.TenantContext,
			) error {
				spacex := tc2.TTx.Space.Query().Where(space.Name("MCP clear-field")).OnlyX(tc2)
				sc := ctxx.NewSpaceContext(tc2, spacex)
				propertyID = sc.TTx.Property.Create().SetSpaceID(spacex.ID).
					SetName(tc.name).SetType(tc.fieldType).SaveX(sc).ID
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			countAssignments := func() int {
				return fixture.db.ReadOnlyConn.FilePropertyAssignment.Query().
					Where(filepropertyassignment.PropertyID(propertyID)).
					CountX(privacy.DecisionContext(context.Background(), privacy.Allow))
			}
			set := func(value string) string {
				rr := fixture.browserAt(currentURL, h.actions.Browse.SetFilePropertyCmd.Endpoint(), url.Values{
					"FileID":     {fixture.fileID},
					"PropertyID": {strconv.FormatInt(propertyID, 10)},
					tc.input:     {value},
				})
				if rr.Code != http.StatusOK {
					t.Fatalf("set %q: status %d: %s", value, rr.Code, rr.Body.String())
				}
				return rr.Body.String()
			}

			assertContains(t, set(tc.value), "«"+tc.name+"» saved.")
			if countAssignments() != 1 {
				t.Fatal("value was not saved")
			}
			assertContains(t, set(""), "«"+tc.name+"» removed.")
			if countAssignments() != 0 {
				t.Fatal("cleared field still has a value")
			}
		})
	}
}
