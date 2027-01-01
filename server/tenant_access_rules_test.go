package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/db/entmain/account"
	entmainschema "github.com/simpledms/simpledms/db/entmain/schema"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/entmain/webauthnchallenge"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/cookiex"
)

func TestSignInCmdRejectsUserWithoutActiveTenantAssignment(t *testing.T) {
	harness := newActionTestHarness(t)

	accountx, tenantx := signUpAccount(t, harness, "inactive-tenant-owner@example.com")
	password := "supersecret"
	setAccountPasswordForTest(t, harness, accountx.ID, password)

	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).
		SetDeletedAt(time.Now()).
		SetDeletedBy(accountx.ID).
		ExecX(context.Background())

	form := url.Values{}
	form.Set("Email", accountx.Email.String())
	form.Set("Password", password)
	form.Set("TwoFactorAuthenticationCode", "")

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.AccountID(accountx.ID)).
		CountX(context.Background())
	if sessionCount != 0 {
		t.Fatalf("expected 0 sessions, got %d", sessionCount)
	}
}

func TestReadOnlyRequestSignsOutUserWithoutActiveTenantAssignment(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.router.RegisterPage(route.DashboardRoute(), harness.actions.Dashboard.DashboardPage.Handler)

	accountx, tenantx := signUpAccount(t, harness, "stale-session-owner@example.com")
	sessionValue := createSessionForAccountForRulesTest(t, harness, accountx.ID)
	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).
		SetDeletedAt(time.Now()).
		SetDeletedBy(accountx.ID).
		ExecX(context.Background())

	req := httptest.NewRequest(http.MethodGet, route.Dashboard(), nil)
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: sessionValue,
		Path:  "/",
	})
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/" {
		t.Fatalf(
			"expected redirect to sign in, got status %d and location %q",
			rr.Code,
			rr.Header().Get("Location"),
		)
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.AccountID(accountx.ID)).
		CountX(context.Background())
	if sessionCount != 0 {
		t.Fatalf("expected 0 sessions, got %d", sessionCount)
	}
}

func TestRouterRejectsExpiredTargetTenantAssignmentWhenAnotherAssignmentIsActive(t *testing.T) {
	harness := newActionTestHarness(t)

	accountx, _ := signUpAccount(t, harness, "active-other-tenant@example.com")
	_, targetTenant := signUpAccount(t, harness, "expired-target-tenant@example.com")
	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(targetTenant.ID).
		SetAccountID(accountx.ID).
		SetRole(tenantrole.User).
		SetIsDefault(false).
		SetExpiresAt(time.Now().Add(-time.Minute)).
		SaveX(context.Background())
	initTenantDB(t, harness, targetTenant)

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/manage-org-users/delete-user-cmd",
		nil,
	)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", route.ManageUsersOfTenant(targetTenant.PublicID.String()))
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: createSessionForAccountForRulesTest(t, harness, accountx.ID),
		Path:  "/",
	})

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}
}

func TestRouterRejectsDeletedTenantUserWithoutPanic(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, tenantx := signUpAccount(t, harness, "deleted-tenant-user@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantUser := tenantDB.ReadWriteConn.User.Query().
		Where(user.AccountID(accountx.ID)).
		OnlyX(ctx)
	tenantUser.Update().SetDeletedAt(time.Now()).SaveX(ctx)

	req := httptest.NewRequest(http.MethodPost, "/-/manage-org-users/delete-user-cmd", nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", route.ManageUsersOfTenant(tenantx.PublicID.String()))
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: createSessionForAccountForRulesTest(t, harness, accountx.ID),
		Path:  "/",
	})
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}
}

func TestRouterRejectsDeletedSpaceWithoutPanic(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, tenantx := signUpAccount(t, harness, "deleted-space@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	spacex := tenantDB.ReadWriteConn.Space.Create().SetName("Deleted Space").SaveX(ctx)
	spacex.Update().SetDeletedAt(time.Now()).SaveX(ctx)

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/manage-org-users/delete-user-cmd",
		nil,
	)
	req.Header.Set("HX-Request", "true")
	req.Header.Set(
		"HX-Current-URL",
		route.ManageUsersOfSpace(tenantx.PublicID.String(), spacex.PublicID.String()),
	)
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: createSessionForAccountForRulesTest(t, harness, accountx.ID),
		Path:  "/",
	})
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}
}

func TestDeleteUserCmdOwningTenantDeletesAccountGlobally(t *testing.T) {
	harness := newActionTestHarness(t)

	ownerAccount, tenantx := signUpAccount(t, harness, "tenant-owner-delete-user@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)

	memberEmail := "member-to-delete@example.com"
	createAccount(t, harness.mainDB, memberEmail, "supersecret")
	memberAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(memberEmail))).
		OnlyX(context.Background())
	memberAccount.Update().
		SetTemporaryTwoFactorAuthKeyEncrypted("pending").
		SetTwoFactoryAuthKeyEncrypted("configured").
		SetTwoFactorAuthRecoveryCodeSalt("salt").
		SetTwoFactorAuthRecoveryCodeHashes([]string{"hash"}).
		ExecX(t.Context())
	for _, id := range []int64{memberAccount.ID, ownerAccount.ID} {
		harness.mainDB.ReadWriteConn.WebAuthnChallenge.Create().
			SetAccountID(id).
			SetChallengeID(fmt.Sprintf("registration-%d", id)).
			SetCeremony("registration").
			SetSessionDataJSON([]byte("{}")).
			SetExpiresAt(time.Now().Add(time.Minute)).
			ExecX(t.Context())
	}

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(tenantx.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(true).
		SetIsDefault(false).
		SaveX(context.Background())

	memberTenantUser := tenantDB.ReadWriteConn.User.Create().
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetEmail(memberAccount.Email).
		SetFirstName(memberAccount.FirstName).
		SetLastName(memberAccount.LastName).
		SaveX(context.Background())

	sessionValue := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)

	form := url.Values{}
	form.Set("UserID", memberTenantUser.PublicID.String())

	req := httptest.NewRequest(http.MethodPost, "/-/manage-org-users/delete-user-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", route.ManageUsersOfTenant(tenantx.PublicID.String()))
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: sessionValue,
		Path:  "/",
	})

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}
	if trigger := rr.Header().Get("HX-Trigger"); trigger != event.UserDeleted.String() {
		t.Fatalf("expected HX-Trigger %q, got %q", event.UserDeleted.String(), trigger)
	}

	memberAccountAfter := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.ID(memberAccount.ID)).
		OnlyX(entmainschema.SkipSoftDelete(context.Background()))
	if memberAccountAfter.DeletedAt.IsZero() {
		t.Fatal("expected member account to be soft deleted")
	}
	if memberAccountAfter.TemporaryTwoFactorAuthKeyEncrypted != "" ||
		memberAccountAfter.TwoFactoryAuthKeyEncrypted != "" ||
		memberAccountAfter.TwoFactorAuthRecoveryCodeSalt != "" ||
		len(memberAccountAfter.TwoFactorAuthRecoveryCodeHashes) != 0 {
		t.Error("deleted account retained two-factor secrets")
	}
	challenges := harness.mainDB.ReadOnlyConn.WebAuthnChallenge
	if challenges.Query().Where(webauthnchallenge.AccountID(memberAccount.ID)).ExistX(t.Context()) {
		t.Error("deleted account retained a passkey challenge")
	}
	if !challenges.Query().Where(webauthnchallenge.AccountID(ownerAccount.ID)).ExistX(t.Context()) {
		t.Error("the owner's passkey challenge was removed")
	}

	memberTenantUserAfter := tenantDB.ReadWriteConn.User.Query().
		Where(user.ID(memberTenantUser.ID)).
		OnlyX(enttenantschema.SkipSoftDelete(context.Background()))
	if memberTenantUserAfter.DeletedAt.IsZero() {
		t.Fatal("expected tenant user to be soft deleted")
	}

	assignmentCount := harness.mainDB.ReadWriteConn.TenantAccountAssignment.Query().
		Where(tenantaccountassignment.AccountID(memberAccount.ID)).
		CountX(context.Background())
	if assignmentCount != 0 {
		t.Fatalf("expected 0 tenant assignments across all tenants, got %d", assignmentCount)
	}
}

func TestDeleteUserCmdDeletedAccountCannotSignIn(t *testing.T) {
	harness := newActionTestHarness(t)

	ownerAccount, tenantx := signUpAccount(t, harness, "tenant-owner-login-block@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)

	memberEmail := "member-login-block@example.com"
	memberPassword := "supersecret"
	createAccount(t, harness.mainDB, memberEmail, memberPassword)
	memberAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(memberEmail))).
		OnlyX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(tenantx.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(true).
		SetIsDefault(false).
		SaveX(context.Background())

	memberTenantUser := tenantDB.ReadWriteConn.User.Create().
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetEmail(memberAccount.Email).
		SetFirstName(memberAccount.FirstName).
		SetLastName(memberAccount.LastName).
		SaveX(context.Background())

	ownerSessionValue := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)

	deleteForm := url.Values{}
	deleteForm.Set("UserID", memberTenantUser.PublicID.String())

	deleteReq := httptest.NewRequest(http.MethodPost, "/-/manage-org-users/delete-user-cmd", strings.NewReader(deleteForm.Encode()))
	deleteReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	deleteReq.Header.Set("HX-Request", "true")
	deleteReq.Header.Set("HX-Current-URL", route.ManageUsersOfTenant(tenantx.PublicID.String()))
	deleteReq.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: ownerSessionValue,
		Path:  "/",
	})

	deleteRR := httptest.NewRecorder()
	harness.router.ServeHTTP(deleteRR, deleteReq)

	if deleteRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, deleteRR.Code)
	}

	signInForm := url.Values{}
	signInForm.Set("Email", memberEmail)
	signInForm.Set("Password", memberPassword)
	signInForm.Set("TwoFactorAuthenticationCode", "")

	signInReq := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(signInForm.Encode()))
	signInReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	signInReq.Header.Set("HX-Request", "true")

	signInRR := httptest.NewRecorder()
	harness.router.ServeHTTP(signInRR, signInReq)

	if signInRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, signInRR.Code)
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.AccountID(memberAccount.ID)).
		CountX(context.Background())
	if sessionCount != 0 {
		t.Fatalf("expected 0 sessions, got %d", sessionCount)
	}
}

func TestDeleteUserCmdRemovesMembershipWhenUserBelongsToMultipleTenants(t *testing.T) {
	harness := newActionTestHarness(t)

	_, owningTenant := signUpAccount(t, harness, "tenant-owner-owning-org@example.com")
	nonOwningTenantOwnerAccount, nonOwningTenant := signUpAccount(t, harness, "tenant-owner-non-owning-org@example.com")
	nonOwningTenantDB := initTenantDB(t, harness, nonOwningTenant)

	memberEmail := "member-multi-org@example.com"
	createAccount(t, harness.mainDB, memberEmail, "supersecret")
	memberAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(memberEmail))).
		OnlyX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(owningTenant.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(true).
		SetIsDefault(false).
		SaveX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(nonOwningTenant.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(false).
		SetIsDefault(false).
		SaveX(context.Background())

	memberTenantUser := nonOwningTenantDB.ReadWriteConn.User.Create().
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetEmail(memberAccount.Email).
		SetFirstName(memberAccount.FirstName).
		SetLastName(memberAccount.LastName).
		SaveX(context.Background())

	sessionValue := createSessionForAccountForRulesTest(t, harness, nonOwningTenantOwnerAccount.ID)

	form := url.Values{}
	form.Set("UserID", memberTenantUser.PublicID.String())

	req := httptest.NewRequest(http.MethodPost, "/-/manage-org-users/delete-user-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", route.ManageUsersOfTenant(nonOwningTenant.PublicID.String()))
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: sessionValue,
		Path:  "/",
	})

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	memberAccountAfter := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.ID(memberAccount.ID)).
		OnlyX(context.Background())
	if !memberAccountAfter.DeletedAt.IsZero() {
		t.Fatal("expected member account not to be deleted")
	}

	assignmentCount := harness.mainDB.ReadWriteConn.TenantAccountAssignment.Query().
		Where(tenantaccountassignment.AccountID(memberAccount.ID)).
		CountX(context.Background())
	if assignmentCount != 1 {
		t.Fatalf("expected 1 tenant assignment, got %d", assignmentCount)
	}

	remainingAssignmentCount := harness.mainDB.ReadWriteConn.TenantAccountAssignment.Query().
		Where(
			tenantaccountassignment.TenantID(owningTenant.ID),
			tenantaccountassignment.AccountID(memberAccount.ID),
		).
		CountX(context.Background())
	if remainingAssignmentCount != 1 {
		t.Fatalf("expected remaining assignment in owning tenant, got %d", remainingAssignmentCount)
	}

	nonOwningAssignmentCount := harness.mainDB.ReadWriteConn.TenantAccountAssignment.Query().
		Where(
			tenantaccountassignment.TenantID(nonOwningTenant.ID),
			tenantaccountassignment.AccountID(memberAccount.ID),
		).
		CountX(context.Background())
	if nonOwningAssignmentCount != 0 {
		t.Fatalf("expected removed assignment in non-owning tenant, got %d", nonOwningAssignmentCount)
	}
}

func TestDeleteUserCmdBlocksTenantOwnerDeletingSelf(t *testing.T) {
	harness := newActionTestHarness(t)

	ownerAccount, tenantx := signUpAccount(t, harness, "tenant-owner-self-delete@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)

	ownerTenantUser := tenantDB.ReadWriteConn.User.Query().
		Where(user.AccountID(ownerAccount.ID)).
		OnlyX(context.Background())

	sessionValue := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)

	form := url.Values{}
	form.Set("UserID", ownerTenantUser.PublicID.String())

	req := httptest.NewRequest(http.MethodPost, "/-/manage-org-users/delete-user-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", route.ManageUsersOfTenant(tenantx.PublicID.String()))
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: sessionValue,
		Path:  "/",
	})

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rr.Code)
	}

	ownerAccountAfter := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.ID(ownerAccount.ID)).
		OnlyX(context.Background())
	if !ownerAccountAfter.DeletedAt.IsZero() {
		t.Fatal("expected owner account not to be deleted")
	}
}

func TestCreateUserCmdForbidsMembersWhoAreNotOwner(t *testing.T) {
	harness := newActionTestHarness(t)

	_, tenantx := signUpAccount(t, harness, "tenant-owner-create-user-setup@example.com")

	memberEmail := "member-create-user@example.com"
	createAccount(t, harness.mainDB, memberEmail, "supersecret")
	memberAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(memberEmail))).
		OnlyX(context.Background())
	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(tenantx.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(true).
		SetIsDefault(true).
		SaveX(context.Background())
	initTenantDB(t, harness, tenantx)

	form := url.Values{}
	form.Set("Role", tenantrole.User.String())
	form.Set("Email", "invited-by-member@example.com")
	form.Set("FirstName", "Invited")
	form.Set("LastName", "User")
	form.Set("Language", language.English.String())

	req := httptest.NewRequest(http.MethodPost, "/-/manage-org-users/create-user-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", route.ManageUsersOfTenant(tenantx.PublicID.String()))
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: createSessionForAccountForRulesTest(t, harness, memberAccount.ID),
		Path:  "/",
	})
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}
	invitedExists := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText("invited-by-member@example.com"))).
		ExistX(context.Background())
	if invitedExists {
		t.Fatal("expected no account to be created")
	}
}

func TestEditAccountCmdAllowsOwningTenantAdmin(t *testing.T) {
	harness := newActionTestHarness(t)

	ownerAccount, owningTenant := signUpAccount(t, harness, "tenant-owner-edit-account@example.com")

	memberEmail := "member-editable@example.com"
	createAccount(t, harness.mainDB, memberEmail, "supersecret")
	memberAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(memberEmail))).
		OnlyX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(owningTenant.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(true).
		SetIsDefault(false).
		SaveX(context.Background())

	sessionValue := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)

	form := url.Values{}
	form.Set("AccountID", memberAccount.PublicID.String())
	form.Set("Language", language.English.String())
	form.Set("SubscribeToNewsletter", "false")

	req := httptest.NewRequest(http.MethodPost, "/-/auth/edit-account-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: sessionValue,
		Path:  "/",
	})

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	memberAccountAfter := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.ID(memberAccount.ID)).
		OnlyX(context.Background())
	if memberAccountAfter.Language != language.English {
		t.Fatalf("expected language %q, got %q", language.English, memberAccountAfter.Language)
	}
}

func TestEditAccountCmdAllowsSelfEditForNonAdminMember(t *testing.T) {
	harness := newActionTestHarness(t)

	_, owningTenant := signUpAccount(t, harness, "tenant-owner-self-edit-setup@example.com")

	memberEmail := "member-self-edit@example.com"
	createAccount(t, harness.mainDB, memberEmail, "supersecret")
	memberAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(memberEmail))).
		OnlyX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(owningTenant.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(true).
		SetIsDefault(false).
		SaveX(context.Background())

	sessionValue := createSessionForAccountForRulesTest(t, harness, memberAccount.ID)

	form := url.Values{}
	form.Set("AccountID", memberAccount.PublicID.String())
	form.Set("Language", language.English.String())
	form.Set("SubscribeToNewsletter", "false")

	req := httptest.NewRequest(http.MethodPost, "/-/auth/edit-account-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: sessionValue,
		Path:  "/",
	})

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	memberAccountAfter := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.ID(memberAccount.ID)).
		OnlyX(context.Background())
	if memberAccountAfter.Language != language.English {
		t.Fatalf("expected language %q, got %q", language.English, memberAccountAfter.Language)
	}
}

func TestEditAccountCmdBlocksNonOwningTenantAdmin(t *testing.T) {
	harness := newActionTestHarness(t)

	_, owningTenant := signUpAccount(t, harness, "tenant-owner-owning-edit@example.com")
	nonOwningTenantOwner, nonOwningTenant := signUpAccount(t, harness, "tenant-owner-non-owning-edit@example.com")

	memberEmail := "member-non-owning-edit@example.com"
	createAccount(t, harness.mainDB, memberEmail, "supersecret")
	memberAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(memberEmail))).
		OnlyX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(owningTenant.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(true).
		SetIsDefault(false).
		SaveX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(nonOwningTenant.ID).
		SetAccountID(memberAccount.ID).
		SetRole(tenantrole.User).
		SetIsOwningTenant(false).
		SetIsDefault(false).
		SaveX(context.Background())

	sessionValue := createSessionForAccountForRulesTest(t, harness, nonOwningTenantOwner.ID)

	form := url.Values{}
	form.Set("AccountID", memberAccount.PublicID.String())
	form.Set("Language", language.English.String())
	form.Set("SubscribeToNewsletter", "false")

	req := httptest.NewRequest(http.MethodPost, "/-/auth/edit-account-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: sessionValue,
		Path:  "/",
	})

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}

	memberAccountAfter := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.ID(memberAccount.ID)).
		OnlyX(context.Background())
	if memberAccountAfter.Language == language.English {
		t.Fatalf("expected language not to be updated to %q", language.English)
	}
}

func createSessionForAccountForRulesTest(
	t testing.TB,
	harness *actionTestHarness,
	accountID int64,
) string {
	t.Helper()

	sessionValue := fmt.Sprintf("rules-session-%d", time.Now().UnixNano())
	expiresAt := time.Now().Add(14 * 24 * time.Hour)

	_, err := harness.mainDB.ReadWriteConn.Session.Create().
		SetValue(sessionmodel.HashValue(sessionValue)).
		SetAccountID(accountID).
		SetIsTemporarySession(false).
		SetExpiresAt(expiresAt).
		SetDeletableAt(expiresAt).
		Save(context.Background())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	return sessionValue
}

func setAccountPasswordForTest(t testing.TB, harness *actionTestHarness, accountID int64, password string) {
	t.Helper()

	const salt = "test-salt"
	hash := identityTestPasswordHash()
	if password != identityTestPassword {
		hash = accountutil.PasswordHash(password, salt)
	}

	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountID).
		SetPasswordSalt(salt).
		SetPasswordHash(hash).
		SetTemporaryPasswordSalt("").
		SetTemporaryPasswordHash("").
		SetTemporaryPasswordExpiresAt(time.Time{}).
		ExecX(context.Background())
}
