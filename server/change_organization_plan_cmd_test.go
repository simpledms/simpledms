package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"entgo.io/ent/dialect/sql"

	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// Owners switch the plan themselves in the organization's Settings; there is no billing yet.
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

	dialog := harness.actions.Dashboard.ChangeOrganizationPlanDialog.ModalLinkAttrs(tenantID, tenantx.Plan)
	// hx-vals sends the current plan as form data
	dialogReq := httptest.NewRequest(http.MethodPost, dialog.HxPost,
		strings.NewReader(url.Values{"Plan": {tenantx.Plan.String()}}.Encode()))
	dialogReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	dialogReq.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: createSessionForAccountForRulesTest(t, harness, ownerAccount.ID),
	})
	dialogReq.Header.Set("HX-Request", "true")
	dialogRR := httptest.NewRecorder()
	harness.router.ServeHTTP(dialogRR, dialogReq)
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
	session := createSessionForAccountForRulesTest(t, harness, accountID)
	form := url.Values{"Plan": {planName}}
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

func organizationPlan(harness *actionTestHarness, tenantID int64) plan.Plan {
	return harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantID).Plan
}

func planChangedMailCount(harness *actionTestHarness, receiverID int64) int {
	return harness.mainDB.ReadWriteConn.Mail.Query().
		Where(mail.HasReceiverWith(account.ID(receiverID)), mail.SubjectEQ("Organization plan changed")).
		CountX(context.Background())
}
