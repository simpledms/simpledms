package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"

	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// Owners switch the plan themselves in the organization's Settings.
// The owner and the system administrator get an email about each change.
func TestChangeOrganizationPlanCmdLetsOwnersSwitchAndNotifiesOwnerAndAdmin(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, true)
	createAccountWithRole(t, harness.mainDB, "plan-admin@example.com", "supersecret", mainrole.Admin)
	ownerAccount, tenantx := signUpAccount(t, harness, "plan-owner@example.com")
	memberAccount := createTenantUser(t, harness, tenantx, "plan-member@example.com", tenantrole.User)
	outsiderAccount, otherTenant := signUpAccount(t, harness, "plan-outsider@example.com")
	initTenantDB(t, harness, tenantx)
	initTenantDB(t, harness, otherTenant)
	harness.router.RegisterPage(route.OrganizationSettingsRoute(), harness.actions.Dashboard.OrganizationSettingsPage.Handler)
	tenantID := tenantx.PublicID.String()
	admin := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.RoleEQ(mainrole.Admin), account.DeletedAtIsNil()).
		Order(account.ByCreatedAt(), account.ByID(sql.OrderAsc())).
		FirstX(context.Background())

	settings := getOrganizationUsagePage(t, harness, ownerAccount.ID, route.OrganizationSettings(tenantID), http.StatusOK)
	for _, want := range []string{"Subscription", tenantx.Plan.String(), "Change plan"} {
		if !strings.Contains(settings, want) {
			t.Fatalf("expected the settings to contain %q", want)
		}
	}

	dialogRR := postChangeOrganizationPlanDialog(t, harness, ownerAccount.ID, tenantID, tenantx.Plan)
	if dialogRR.Code != http.StatusOK || !strings.Contains(dialogRR.Body.String(), "Unlimited") {
		t.Fatalf("expected the plan dialog to offer the plans, got %d", dialogRR.Code)
	}

	for _, tc := range []struct {
		name      string
		accountID int64
	}{
		{name: "member", accountID: memberAccount.ID},
		{name: "outsider", accountID: outsiderAccount.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := postChangeOrganizationPlan(t, harness, tc.accountID, tenantID, plan.Unlimited.String()).Code; code == http.StatusOK {
				t.Fatal("expected the plan change to be refused")
			}
		})
	}
	if got := organizationPlan(harness, tenantx.ID); got != tenantx.Plan {
		t.Fatalf("expected the refused changes to keep the plan, got %s", got)
	}

	if code := postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantID, plan.Unknown.String()).Code; code != http.StatusBadRequest {
		t.Fatalf("expected an invalid plan to be rejected, got %d", code)
	}

	targetPlan := plan.Pro
	if tenantx.Plan == plan.Pro {
		targetPlan = plan.Unlimited
	}
	rr := postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantID, targetPlan.String())
	if rr.Code != http.StatusOK || !strings.Contains(rr.Header().Get("HX-Trigger"), "organizationPlanChanged") {
		t.Fatalf("expected the owner's change to succeed, got %d %q", rr.Code, rr.Header().Get("HX-Trigger"))
	}
	if got := organizationPlan(harness, tenantx.ID); got != targetPlan {
		t.Fatalf("expected plan %s, got %s", targetPlan, got)
	}
	for _, receiverID := range []int64{ownerAccount.ID, admin.ID} {
		if got := planChangedMailCount(harness, receiverID); got != 1 {
			t.Fatalf("expected one plan change mail for account %d, got %d", receiverID, got)
		}
	}

	// choosing the current plan changes nothing and sends no mail
	postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantID, targetPlan.String())
	if got := planChangedMailCount(harness, ownerAccount.ID); got != 1 {
		t.Fatalf("expected no mail for an unchanged plan, got %d", got)
	}
}

// Organizations created before plans existed, or restored from a backup without one, have
// no plan. Their owners must still be able to choose one.
func TestChangeOrganizationPlanDialogLetsOwnersWithoutPlanChooseOne(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, true)
	ownerAccount, tenantx := signUpAccount(t, harness, "plan-unknown@example.com")
	initTenantDB(t, harness, tenantx)
	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).SetPlan(plan.Unknown).ExecX(context.Background())
	tenantID := tenantx.PublicID.String()

	dialogRR := postChangeOrganizationPlanDialog(t, harness, ownerAccount.ID, tenantID, plan.Unknown)
	if dialogRR.Code != http.StatusOK || !strings.Contains(dialogRR.Body.String(), `value="Pro"`) {
		t.Fatalf("expected the plan dialog to offer the plans, got %d: %s", dialogRR.Code, dialogRR.Body.String())
	}

	rr := postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantID, plan.Pro.String())
	if rr.Code != http.StatusOK {
		t.Fatalf("expected the owner's change to succeed, got %d", rr.Code)
	}
	if got := organizationPlan(harness, tenantx.ID); got != plan.Pro {
		t.Fatalf("expected plan %s, got %s", plan.Pro, got)
	}
}

// Owners switch to a paid plan, which is charged by invoice. The owner must accept this in the
// dialog, and the time of the acceptance is recorded with the change. There is no way back to
// Trial for owners.
func TestChangeOrganizationPlanCmdRequiresAcceptingInvoiceChargesForPaidPlans(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, true)
	ownerAccount, tenantx := signUpAccount(t, harness, "plan-invoice@example.com")
	initTenantDB(t, harness, tenantx)
	tenantID := tenantx.PublicID.String()

	dialogRR := postChangeOrganizationPlanDialog(t, harness, ownerAccount.ID, tenantID, tenantx.Plan)
	if dialogRR.Code != http.StatusOK || !strings.Contains(dialogRR.Body.String(), `name="AcceptChargesByInvoice"`) {
		t.Fatalf("expected the plan dialog to ask for accepting invoice charges, got %d", dialogRR.Code)
	}

	for _, want := range []string{"5.0 GiB of storage per user", "You cannot switch back to the Trial"} {
		if !strings.Contains(dialogRR.Body.String(), want) {
			t.Fatalf("expected the plan dialog to state %q", want)
		}
	}

	for _, paidPlan := range []plan.Plan{plan.Pro, plan.Unlimited} {
		form := paidPlanForm(paidPlan.String())
		form.Del("AcceptChargesByInvoice")
		rr := postChangeOrganizationPlanForm(t, harness, ownerAccount.ID, tenantID, form)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("switch to %s without accepting invoice charges: status %d, want 400", paidPlan, rr.Code)
		}
	}
	tenantAfterRejection := harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantx.ID)
	if tenantAfterRejection.Plan != tenantx.Plan || tenantAfterRejection.InvoiceChargesAcceptedAt != nil {
		t.Fatalf("rejected switch changed the organization: plan %s, accepted at %v",
			tenantAfterRejection.Plan, tenantAfterRejection.InvoiceChargesAcceptedAt)
	}

	beforeAcceptance := time.Now().Add(-time.Second)
	if rr := postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantID, plan.Pro.String()); rr.Code != http.StatusOK {
		t.Fatalf("switch to Pro with accepted invoice charges: status %d, want 200", rr.Code)
	}
	tenantAfterAcceptance := harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantx.ID)
	if tenantAfterAcceptance.Plan != plan.Pro {
		t.Fatalf("expected plan %s, got %s", plan.Pro, tenantAfterAcceptance.Plan)
	}
	if rr := postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantID, plan.Pro.String()); rr.Code != http.StatusBadRequest ||
		!strings.Contains(rr.Body.String(), "The organization already has this plan.") {
		t.Fatalf("choosing the current plan: status %d, want 400 with a reason", rr.Code)
	}
	if acceptedAt := tenantAfterAcceptance.InvoiceChargesAcceptedAt; acceptedAt == nil || acceptedAt.Before(beforeAcceptance) {
		t.Fatalf("acceptance time not recorded: %v", acceptedAt)
	}

	if strings.Contains(postChangeOrganizationPlanDialog(t, harness, ownerAccount.ID, tenantID, plan.Pro).Body.String(), `value="Trial"`) {
		t.Fatal("the plan dialog offers Trial")
	}
	rr := postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantID, plan.Trial.String())
	if rr.Code != http.StatusBadRequest || organizationPlan(harness, tenantx.ID) != plan.Pro {
		t.Fatalf("switch back to Trial: status %d, plan %s, want 400 and Pro", rr.Code, organizationPlan(harness, tenantx.ID))
	}
}

// Plans set the storage quota, which is enforced in SaaS mode only.
func TestChangeOrganizationPlanCmdExistsOnlyInSaaSMode(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, false)
	ownerAccount, tenantx := signUpAccount(t, harness, "plan-self-hosted@example.com")
	initTenantDB(t, harness, tenantx)

	rr := postChangeOrganizationPlan(t, harness, ownerAccount.ID, tenantx.PublicID.String(), plan.Unlimited.String())
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rr.Code)
	}
}

func postChangeOrganizationPlan(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
	tenantID string,
	planName string,
) *httptest.ResponseRecorder {
	t.Helper()
	return postChangeOrganizationPlanForm(t, harness, accountID, tenantID, paidPlanForm(planName))
}

func paidPlanForm(planName string) url.Values {
	return url.Values{
		"Plan":                   {planName},
		"AcceptChargesByInvoice": {"true"},
		"Street":                 {"Bahnhofstrasse"},
		"HouseNumber":            {"2a"},
		"PostalCode":             {"8001"},
		"City":                   {"Zürich"},
		"Country":                {"Switzerland"},
	}
}

func postChangeOrganizationPlanForm(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
	tenantID string,
	form url.Values,
) *httptest.ResponseRecorder {
	t.Helper()
	session := createSessionForAccountForRulesTest(t, harness, accountID)
	req := httptest.NewRequest(
		http.MethodPost,
		harness.actions.Dashboard.ChangeOrganizationPlanCmd.TenantEndpoint(tenantID),
		strings.NewReader(form.Encode()),
	)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	return rr
}

// postChangeOrganizationPlanDialog opens the dialog as the "Change plan" button does, with
// its hx-vals as form data.
func postChangeOrganizationPlanDialog(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
	tenantID string,
	tenantPlan plan.Plan,
) *httptest.ResponseRecorder {
	t.Helper()
	dialog := harness.actions.Dashboard.ChangeOrganizationPlanDialog.ModalLinkAttrs(tenantID, tenantPlan)
	var vals map[string]any
	if err := json.Unmarshal([]byte(dialog.HxVals), &vals); err != nil {
		t.Fatalf("decode hx-vals: %v", err)
	}
	// htmx sends each value of hx-vals as a string
	form := url.Values{}
	for key, value := range vals {
		form.Set(key, fmt.Sprint(value))
	}
	req := httptest.NewRequest(http.MethodPost, dialog.HxPost, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: createSessionForAccountForRulesTest(t, harness, accountID),
	})
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	return rr
}

func organizationPlan(harness *actionTestHarness, tenantID int64) plan.Plan {
	return harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantID).Plan
}

func planChangedMailCount(harness *actionTestHarness, receiverID int64) int {
	return harness.mainDB.ReadWriteConn.Mail.Query().
		Where(mail.HasReceiverWith(account.ID(receiverID)), mail.SubjectEQ("Organization plan changed")).
		CountX(context.Background())
}

func TestPaidPlanRequiresBillingAddressAndVATForEUAndEEACompanies(t *testing.T) {
	h := newActionTestHarnessWithSaaS(t, true)
	owner, organization := signUpAccount(t, h, "billing@example.com")
	initTenantDB(t, h, organization)
	id := organization.PublicID.String()
	ctx := context.Background()
	h.mainDB.ReadWriteConn.Tenant.UpdateOneID(organization.ID).SetTimeZone("Asia/Tokyo").ExecX(ctx)
	submit := func(form url.Values, want int) {
		t.Helper()
		rr := postChangeOrganizationPlanForm(t, h, owner.ID, id, form)
		if rr.Code != want {
			t.Fatalf("switch plan: got %d, want %d: %s", rr.Code, want, rr.Body)
		}
	}
	for _, field := range []string{"Street", "PostalCode", "City", "Country"} {
		form := paidPlanForm("Pro")
		form.Set(field, "  ")
		submit(form, http.StatusBadRequest)
	}
	form := paidPlanForm("Pro")
	for _, countryName := range []string{"Germany", "Norway", "Unknown", "Atlantis"} {
		form.Set("Country", countryName)
		form.Set("VATNumber", "  ")
		submit(form, http.StatusBadRequest)
	}
	current := h.mainDB.ReadWriteConn.Tenant.GetX(ctx, organization.ID)
	if current.Plan != organization.Plan || current.InvoiceChargesAcceptedAt != nil ||
		current.Street != "" || current.Country != organization.Country ||
		planChangedMailCount(h, owner.ID) != 0 {
		t.Fatal("rejected billing details changed the organization or queued a plan email")
	}

	form.Set("Street", "  Hauptstrasse ")
	form.Set("AdditionalAddressInfo", "c/o Example")
	form.Set("PostalCode", "01067")
	form.Set("City", "Dresden")
	form.Set("Country", "Germany")
	form.Set("VATNumber", " DE123456789 ")
	submit(form, http.StatusOK)
	current = h.mainDB.ReadWriteConn.Tenant.GetX(ctx, organization.ID)
	if current.TimeZone != "Asia/Tokyo" || current.VatID != "DE123456789" {
		t.Fatal("billing update lost the time zone override or failed to save the VAT number")
	}
	dialog := postChangeOrganizationPlanDialog(t, h, owner.ID, id, plan.Pro)
	for _, field := range []string{"Street", "HouseNumber", "AdditionalAddressInfo", "PostalCode",
		"City", "Country", "VATNumber"} {
		assertContains(t, dialog.Body.String(), `name="`+field+`"`)
		assertContains(t, dialog.Body.String(), `value="`+strings.TrimSpace(form.Get(field))+`"`)
	}
	assertContains(t, dialog.Body.String(), `value="Germany" selected`)

	form.Set("Plan", "Unlimited")
	form.Set("Country", "Other")
	form.Del("HouseNumber")
	form.Del("AdditionalAddressInfo")
	form.Del("VATNumber")
	submit(form, http.StatusOK)
	current = h.mainDB.ReadWriteConn.Tenant.GetX(ctx, organization.ID)
	if current.VatID != "" || current.HouseNumber != "" || current.AdditionalAddressInfo != "" {
		t.Fatal("outdated optional billing details retained")
	}
}
