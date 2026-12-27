package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/enttenant"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/fileutil"
)

// The Usage page shows storage use against the plan's quota to all members of an
// organization, not only to its owners, and the rail lists it in the organization section.
func TestOrganizationUsagePageShowsStorageQuotaToAllMembers(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, true)
	ownerAccount, tenantx := signUpAccount(t, harness, "usage-owner@example.com")
	memberAccount := createTenantUser(t, harness, tenantx, "usage-member@example.com", tenantrole.User)
	_, otherTenant := signUpAccount(t, harness, "usage-outsider@example.com")
	initTenantDB(t, harness, tenantx)
	initTenantDB(t, harness, otherTenant)
	outsiderAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText("usage-outsider@example.com"))).
		OnlyX(context.Background())
	harness.router.RegisterPage(
		route.OrganizationUsageRoute(),
		harness.actions.Dashboard.OrganizationUsagePage.Handler,
	)

	usageURL := route.OrganizationUsage(tenantx.PublicID.String())
	// owner and member are the organization's active users
	quota := fileutil.FormatSize(filesystem.NewStorageQuota(true).LimitBytesForPlan(tenantx.Plan, 2))
	activeUsageLink := regexp.MustCompile(regexp.QuoteMeta("href=\""+usageURL+"\"") + `[^>]*aria-current="page"`)

	for _, tc := range []struct {
		name      string
		accountID int64
	}{
		{name: "owner", accountID: ownerAccount.ID},
		{name: "member", accountID: memberAccount.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := getOrganizationUsagePage(t, harness, tc.accountID, usageURL, http.StatusOK)
			for _, want := range []string{"Storage used", "0 B", "Storage quota", quota, "Storage remaining"} {
				if !strings.Contains(body, want) {
					t.Fatalf("expected usage page to contain %q", want)
				}
			}
			if !activeUsageLink.MatchString(body) {
				t.Fatal("expected the rail to list Usage as the active destination")
			}
		})
	}

	t.Run("outsider", func(t *testing.T) {
		session := createSessionForAccountForRulesTest(t, harness, outsiderAccount.ID)
		req := httptest.NewRequest(http.MethodGet, usageURL, nil)
		req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)
		if rr.Code == http.StatusOK || strings.Contains(rr.Body.String(), "Storage used") {
			t.Fatalf("expected an account outside the organization to be refused, got %d", rr.Code)
		}
	})

}

// When the storage is full, owners can act themselves and members have to ask an owner.
func TestOrganizationUsagePageSaysWhatToDoWhenStorageIsFull(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, true)
	ownerAccount, tenantx := signUpAccount(t, harness, "usage-full-owner@example.com")
	memberAccount := createTenantUser(t, harness, tenantx, "usage-full-member@example.com", tenantrole.User)
	tenantDB := initTenantDB(t, harness, tenantx)
	harness.router.RegisterPage(
		route.OrganizationUsageRoute(),
		harness.actions.Dashboard.OrganizationUsagePage.Handler,
	)
	err := withTenantContext(t, harness, ownerAccount, tenantx, tenantDB, func(
		_ *entmain.Tx, _ *enttenant.Tx, tenantCtx *ctxx.TenantContext,
	) error {
		quota := filesystem.NewStorageQuota(true).LimitBytesForPlan(tenantx.Plan, 2)
		return tenantCtx.TTx.StoredFile.Create().
			SetFilename("full.pdf").
			SetSize(quota).
			SetSizeInStorage(quota).
			SetStorageType(storagetype.Local).
			SetStoragePath("test").
			SetStorageFilename("full.pdf").
			SetTemporaryStoragePath("test").
			SetTemporaryStorageFilename("full.pdf").
			SetUploadSucceededAt(time.Now()).
			Exec(tenantprivacy.DecisionContext(tenantCtx, tenantprivacy.Allow))
	})
	if err != nil {
		t.Fatal(err)
	}

	usageURL := route.OrganizationUsage(tenantx.PublicID.String())
	owner := getOrganizationUsagePage(t, harness, ownerAccount.ID, usageURL, http.StatusOK)
	if !strings.Contains(owner, "Permanently delete files or change the plan.") {
		t.Error("the owner is not told how to get more storage")
	}
	member := getOrganizationUsagePage(t, harness, memberAccount.ID, usageURL, http.StatusOK)
	if !strings.Contains(member, "Ask an owner of the organization for more storage.") ||
		strings.Contains(member, "change the plan") {
		t.Error("the member is not told to ask an owner")
	}
}

// The storage quota is enforced in SaaS mode only, thus there is no Usage page otherwise.
func TestOrganizationUsagePageExistsOnlyInSaaSMode(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, false)
	ownerAccount, tenantx := signUpAccount(t, harness, "usage-self-hosted@example.com")
	initTenantDB(t, harness, tenantx)
	harness.router.RegisterPage(
		route.OrganizationUsageRoute(),
		harness.actions.Dashboard.OrganizationUsagePage.Handler,
	)
	harness.router.RegisterPage(
		route.OrganizationSettingsRoute(),
		harness.actions.Dashboard.OrganizationSettingsPage.Handler,
	)

	usageURL := route.OrganizationUsage(tenantx.PublicID.String())
	getOrganizationUsagePage(t, harness, ownerAccount.ID, usageURL, http.StatusNotFound)

	settings := getOrganizationUsagePage(
		t, harness, ownerAccount.ID, route.OrganizationSettings(tenantx.PublicID.String()), http.StatusOK,
	)
	if strings.Contains(settings, usageURL) {
		t.Fatal("expected the rail not to link the Usage page outside SaaS mode")
	}
}

func getOrganizationUsagePage(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
	url string,
	wantStatus int,
) string {
	t.Helper()
	session := createSessionForAccountForRulesTest(t, harness, accountID)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	if rr.Code != wantStatus {
		t.Fatalf("GET %s: status = %d, want %d", url, rr.Code, wantStatus)
	}
	return rr.Body.String()
}
