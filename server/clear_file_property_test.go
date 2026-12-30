package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	"github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/ui/uix/route"
)

func createFieldForTest(
	t *testing.T, h *actionTestHarness, fixture *mcpFixture, name string, fieldType fieldtype.FieldType,
) int64 {
	t.Helper()
	var propertyID int64
	if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		spacex := tc.TTx.Space.Query().Where(space.PublicID(entx.NewCIText(fixture.spaceID))).OnlyX(tc)
		sc := ctxx.NewSpaceContext(tc, spacex)
		propertyID = sc.TTx.Property.Create().SetSpaceID(spacex.ID).
			SetName(name).SetType(fieldType).SaveX(sc).ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return propertyID
}

func TestUnusableFieldValuesNameTheField(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "unusable-value")
	currentURL := route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID)

	for _, tc := range []struct {
		name      string
		fieldType fieldtype.FieldType
		input     string
		value     string
		message   string
	}{
		{"Quantity", fieldtype.Number, "NumberValue", "1.5", "«Quantity» must be a whole number."},
		{
			"Meters", fieldtype.Number, "NumberValue", "99999999999999999999",
			"Number value is out of range.",
		},
		{"Total", fieldtype.Money, "MoneyValue", "abc", "«Total» must be an amount with at most two decimals."},
		// 1234 for some readers and 1.23 for others
		{
			"Fee", fieldtype.Money, "MoneyValue", "1.234",
			"«Fee» must be an amount with at most two decimals.",
		},
		{"Due date", fieldtype.Date, "DateValue", "20266-03-15", "«Due date» must be a valid date."},
		// what browsers send for a year typed with two digits
		{
			"Paid on", fieldtype.Date, "DateValue", "0026-03-15",
			"«Paid on» needs a year with four digits.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			propertyID := strconv.FormatInt(
				createFieldForTest(t, h, fixture, tc.name, tc.fieldType), 10,
			)
			saved := fixture.browserAt(
				currentURL, h.actions.Browse.SetFilePropertyCmd.Endpoint(), url.Values{
					"FileID":     {fixture.fileID},
					"PropertyID": {propertyID},
					tc.input:     {tc.value},
				},
			)
			filtered := fixture.browserAt(
				currentURL, h.actions.Browse.UpdatePropertyFilterCmd.Endpoint(), url.Values{
					"CurrentDirID": {fixture.rootID},
					"PropertyID":   {propertyID},
					"Operator":     {"equals"},
					"Value":        {tc.value},
				},
			)
			for name, rr := range map[string]*httptest.ResponseRecorder{
				"field": saved, "filter": filtered,
			} {
				if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), tc.message) {
					t.Errorf("%s: status %d, want 400 and %q: %s", name, rr.Code, tc.message, rr.Body)
				}
				if location := rr.Header().Get("HX-Replace-Url"); location != "" {
					t.Errorf("%s was applied: %s", name, location)
				}
			}
		})
	}
}

func TestAmountsCanBeTypedInLocalNotations(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "amounts")
	currentURL := route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID)
	propertyID := createFieldForTest(t, h, fixture, "Amount", fieldtype.Money)

	for input, want := range map[string]int{
		"1234.5": 123450, "1'234.50": 123450, "1’234.50": 123450, "1.234,50": 123450,
		"1,234.50": 123450, "1 234,50": 123450, "12,5": 1250, "1.234.567": 123456700, "-0,05": -5,
	} {
		for _, endpoint := range []string{
			h.actions.Browse.SetFilePropertyCmd.Endpoint(),
			h.actions.Browse.AddFilePropertyValueCmd.Endpoint(),
		} {
			rr := fixture.browserAt(currentURL, endpoint, url.Values{
				"FileID":     {fixture.fileID},
				"PropertyID": {strconv.FormatInt(propertyID, 10)},
				"MoneyValue": {input},
			})
			if rr.Code != http.StatusOK {
				t.Errorf("%s %q: status %d: %s", endpoint, input, rr.Code, rr.Body)
				continue
			}
			got := fixture.db.ReadOnlyConn.FilePropertyAssignment.Query().
				Where(filepropertyassignment.PropertyID(propertyID)).
				OnlyX(privacy.DecisionContext(context.Background(), privacy.Allow)).NumberValue
			if got != want {
				t.Errorf("%s %q: saved %d, want %d", endpoint, input, got, want)
			}
		}
	}
}

// Files can only have tags, so a filter for a group would always be empty.
func TestTagFiltersOfferNoGroups(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "tag-filters")
	if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		spacex := tc.TTx.Space.Query().Where(space.PublicID(entx.NewCIText(fixture.spaceID))).OnlyX(tc)
		sc := ctxx.NewSpaceContext(tc, spacex)
		for name, typex := range map[string]tagtype.TagType{
			"Urgent": tagtype.Simple, "Customers": tagtype.Group,
		} {
			sc.TTx.Tag.Create().SetSpaceID(spacex.ID).SetName(name).SetType(typex).SaveX(sc)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rr := fixture.browserAt(
		route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID),
		h.actions.Browse.ListFilterTagsPartial.Endpoint(),
		url.Values{"CurrentDirID": {fixture.rootID}},
	)
	assertContains(t, rr.Body.String(), "Urgent")
	if strings.Contains(rr.Body.String(), "Customers") {
		t.Errorf("the group is offered as a filter: %s", rr.Body)
	}
}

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
			propertyID := createFieldForTest(t, h, fixture, tc.name, tc.fieldType)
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
