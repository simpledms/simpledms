package server

import (
	"context"
	"encoding/json"
	"fmt"
	htmlstd "html"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/simpledms/simpledms/action"
	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	ui2 "github.com/simpledms/simpledms/core/ui"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	migratemain "github.com/simpledms/simpledms/db/entmain/migrate"
	"github.com/simpledms/simpledms/db/entmain/passkeycredential"
	_ "github.com/simpledms/simpledms/db/entmain/runtime"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/i18n"
	appmodel "github.com/simpledms/simpledms/model/main/app"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	systemconfigmodel "github.com/simpledms/simpledms/model/main/systemconfig"
	"github.com/simpledms/simpledms/model/main/systemstatus"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	"github.com/simpledms/simpledms/pathx"
	"github.com/simpledms/simpledms/pluginx"
	"github.com/simpledms/simpledms/ui"
	"github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/httpx"
)

type actionTestHarness struct {
	tb        testing.TB
	mainDB    *sqlx.MainDB
	tenantDBs *tenantdbs.TenantDBs
	infra     *common.Infra
	actions   *action.Actions
	router    *Router
	metaPath  string
	i18n      *i18n.I18n
}

type testS3Config struct {
	client            *minio.Client
	bucketName        string
	disableEncryption bool
}

func newActionTestHarness(t testing.TB) *actionTestHarness {
	return newActionTestHarnessWithSaaS(t, true) // saas mode required for registration
}

func newActionTestHarnessWithSaaS(t testing.TB, isSaaSModeEnabled bool) *actionTestHarness {
	return newActionTestHarnessWithSaaSAndS3Config(t, isSaaSModeEnabled, nil)
}

func newActionTestHarnessWithS3(t testing.TB) *actionTestHarness {
	return newActionTestHarnessWithSaaSAndS3(t, true) // saas mode required for registration
}

func newActionTestHarnessWithS3AndEncryption(t testing.TB, disableEncryption bool) *actionTestHarness {
	s3Config := newTestS3Config(t)
	s3Config.disableEncryption = disableEncryption

	return newActionTestHarnessWithSaaSAndS3Config(t, true, s3Config) // saas mode required for registration
}

func runWithFileEncryptionModes(t *testing.T, testFn func(t *testing.T, disableEncryption bool)) {
	t.Helper()

	testCases := []struct {
		name              string
		disableEncryption bool
	}{
		{name: "encryption-enabled", disableEncryption: false},
		{name: "encryption-disabled", disableEncryption: true},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			testFn(t, tc.disableEncryption)
		})
	}
}

func newActionTestHarnessWithSaaSAndS3(t testing.TB, isSaaSModeEnabled bool) *actionTestHarness {
	s3Config := newTestS3Config(t)
	return newActionTestHarnessWithSaaSAndS3Config(t, isSaaSModeEnabled, s3Config)
}

func newActionTestHarnessWithSaaSAndS3Config(t testing.TB, isSaaSModeEnabled bool, s3Config *testS3Config) *actionTestHarness {
	t.Helper()

	metaPath := t.TempDir()
	migrationsMainFS, err := migratemain.NewMigrationsMainFS()
	if err != nil {
		t.Fatal(err)
	}

	mainDB := dbMigrationsMainDB(true, metaPath, migrationsMainFS)
	t.Cleanup(func() {
		err := mainDB.Close()
		if err != nil {
			t.Fatalf("close main db: %v", err)
		}
	})
	if s3Config != nil {
		t.Cleanup(func() {
			cleanupS3TestObjects(t, mainDB, s3Config)
		})
	}

	publicOrigin := strings.TrimSpace(os.Getenv("SIMPLEDMS_PUBLIC_ORIGIN"))
	webauthnRPID := strings.TrimSpace(os.Getenv("SIMPLEDMS_WEBAUTHN_RP_ID"))
	webauthnRPName := strings.TrimSpace(os.Getenv("SIMPLEDMS_WEBAUTHN_RP_NAME"))

	systemConfig := initSystemConfig(t, mainDB, isSaaSModeEnabled, publicOrigin, webauthnRPID, webauthnRPName)

	templates := template.New("app")
	templates.Funcs(ui.TemplateFuncMap(templates, newEmbeddedAssetVersionsForTest(t)))
	templates, err = templates.ParseFS(ui2.WidgetFS, "widget/*.gohtml")
	if err != nil {
		t.Fatal(err)
	}
	templates, err = templates.ParseFS(partial.TemplateFS, "*.gohtml")
	if err != nil {
		t.Fatal(err)
	}

	renderer := ui.NewRenderer(templates)
	i18nx := i18n.NewI18n()

	fileSystem := filesystem.NewFileSystem() //nolint:staticcheck // S3FileSystem requires the folder adapter.
	s3FileSystem := filesystem.NewS3FileSystem(
		nil,
		"",
		fileSystem,
		false,
		filesystem.NewStorageQuota(isSaaSModeEnabled),
	)
	if s3Config != nil {
		s3FileSystem = filesystem.NewS3FileSystem(
			s3Config.client,
			s3Config.bucketName,
			fileSystem,
			s3Config.disableEncryption,
			filesystem.NewStorageQuota(isSaaSModeEnabled),
		)
	}

	infra := common.NewInfra(
		renderer,
		metaPath,
		s3FileSystem,
		common.NewFileRepository(),
		pluginx.NewRegistry(),
		systemConfig,
	)

	tenantDBs := newTenantDBs(true, metaPath)
	router := NewRouter(mainDB, tenantDBs, infra, true, i18nx, nil)
	var statusS3Client *minio.Client
	if s3Config != nil {
		statusS3Client = s3Config.client
	} else {
		statusS3Client = newStubS3Client(t, http.StatusOK)
	}
	systemStatusChecker := systemstatus.NewSystemStatusChecker(
		systemConfig,
		statusS3Client,
		true,
		s3FileSystem.IsFileEncryptionDisabled(),
		false,
		systemstatus.NewRuntimeStatus(80, metaPath, nil),
	)
	actions := action.NewActions(infra, tenantDBs, true, systemStatusChecker)
	router.RegisterActions(actions)
	router.registerSignInPage(actions.Auth.SignInPage.Handler)

	return &actionTestHarness{
		tb:        t,
		mainDB:    mainDB,
		tenantDBs: tenantDBs,
		infra:     infra,
		actions:   actions,
		router:    router,
		metaPath:  metaPath,
		i18n:      i18nx,
	}
}

func cleanupS3TestObjects(t testing.TB, mainDB *sqlx.MainDB, s3Config *testS3Config) {
	t.Helper()

	if s3Config.client == nil || s3Config.bucketName == "" {
		return
	}

	ctx := context.Background()
	accounts := mainDB.ReadOnlyConn.Account.Query().AllX(ctx)
	tenants := mainDB.ReadOnlyConn.Tenant.Query().AllX(ctx)

	prefixes := make([]string, 0, len(accounts)+len(tenants)*3)
	for _, accountx := range accounts {
		prefixes = append(prefixes, pathx.S3TemporaryAccountStoragePrefix(accountx.PublicID.String()))
	}
	for _, tenantx := range tenants {
		tenantID := tenantx.PublicID.String()
		prefixes = append(prefixes,
			pathx.S3StoragePrefix(tenantID),
			pathx.S3TemporaryStoragePrefix(tenantID),
			pathx.S3SqliteReplicationPrefix(tenantID),
		)
	}

	for _, prefix := range prefixes {
		if prefix == "" {
			continue
		}
		cleanupS3Prefix(t, s3Config.client, s3Config.bucketName, prefix)
	}
}

func cleanupS3Prefix(t testing.TB, client *minio.Client, bucketName, prefix string) {
	t.Helper()

	ctx := context.Background()
	for object := range client.ListObjects(ctx, bucketName, minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: true,
	}) {
		if object.Err != nil {
			t.Logf("list objects %s: %v", prefix, object.Err)
			continue
		}

		if err := client.RemoveObject(ctx, bucketName, object.Key, minio.RemoveObjectOptions{}); err != nil {
			t.Logf("remove object %s: %v", object.Key, err)
		}
	}
}

// newStubS3Client returns a client for a local S3 stub that answers every request with
// status, for example to stage a reachable or failing bucket check.
func newStubS3Client(t testing.TB, status int) *minio.Client {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(status)
	}))
	t.Cleanup(server.Close)

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds: credentials.NewStaticV4("stub-access-key", "stub-secret-key", ""),
		// avoids the bucket location lookup
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("init stub s3 client: %v", err)
	}
	return client
}

func newTestS3Config(t testing.TB) *testS3Config {
	t.Helper()

	endpoint := envOrDefault("SIMPLEDMS_S3_ENDPOINT", "localhost:7070")
	accessKey := envOrDefault("SIMPLEDMS_S3_ACCESS_KEY_ID", "unsafe-placeholder-access-key-id")
	secretKey := envOrDefault("SIMPLEDMS_S3_SECRET_ACCESS_KEY", "unsafe-placeholder-secret-access-key")
	bucketName := envOrDefault("SIMPLEDMS_S3_BUCKET_NAME", "simpledms")
	useSSL := envOrDefaultBool("SIMPLEDMS_S3_USE_SSL", false)
	disableEncryption := envOrDefaultBool("SIMPLEDMS_DISABLE_FILE_ENCRYPTION", false)

	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		t.Fatalf("init s3 client: %v", err)
	}

	ctx := context.Background()
	exists, err := client.BucketExists(ctx, bucketName)
	if err != nil {
		t.Fatalf("s3 bucket exists: %v", err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{}); err != nil {
			t.Fatalf("create s3 bucket: %v", err)
		}
	}

	return &testS3Config{
		client:            client,
		bucketName:        bucketName,
		disableEncryption: disableEncryption,
	}
}

func envOrDefault(key, fallback string) string {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	return val
}

func envOrDefaultBool(key string, fallback bool) bool {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(val)
	if err != nil {
		return fallback
	}
	return parsed
}

func initSystemConfig(
	t testing.TB,
	mainDB *sqlx.MainDB,
	isSaaSModeEnabled bool,
	publicOrigin,
	webauthnRPID,
	webauthnRPName string,
) *systemconfigmodel.SystemConfig {
	t.Helper()

	ctx := context.Background()
	tx, err := mainDB.ReadWriteConn.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}

	err = appmodel.InitAppWithoutCustomContext(
		ctx,
		tx,
		"",
		true,
		appmodel.S3Config{},
		appmodel.TLSConfig{},
		appmodel.MailerConfig{},
		appmodel.OCRConfig{},
		appmodel.TurnstileConfig{},
	)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	systemConfigx := mainDB.ReadOnlyConn.SystemConfig.Query().FirstX(ctx)
	return systemconfigmodel.NewSystemConfig(
		systemConfigx,
		isSaaSModeEnabled,
		false,
		true,
		publicOrigin,
		webauthnRPID,
		webauthnRPName,
	)
}

func createAccount(t testing.TB, mainDB *sqlx.MainDB, email, password string) {
	createAccountWithRole(t, mainDB, email, password, mainrole.User)
}

func createAccountWithRole(
	t testing.TB,
	mainDB *sqlx.MainDB,
	email,
	password string,
	role mainrole.MainRole,
) {
	t.Helper()

	salt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}

	passwordHash := accountutil.PasswordHash(password, salt)

	mainDB.ReadWriteConn.Account.Create().
		SetEmail(entx.NewCIText(email)).
		SetFirstName("Test").
		SetLastName("User").
		SetLanguage(language.Unknown).
		SetRole(role).
		SetPasswordSalt(salt).
		SetPasswordHash(passwordHash).
		SaveX(context.Background())
}

func signInAndGetSessionCookie(t testing.TB, harness *actionTestHarness, email, password string) *http.Cookie {
	t.Helper()

	ctx := context.Background()
	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(email))).
		OnlyX(ctx)
	if !accountx.QueryTenants().ExistX(ctx) {
		tenantx := createTenantWithPasskeyPolicy(
			t,
			harness.mainDB,
			"Test Tenant",
			false,
			true,
		)
		assignAccountToTenant(
			t,
			harness.mainDB,
			tenantx.ID,
			accountx.ID,
			tenantrole.Owner,
			false,
		)
	}

	form := url.Values{}
	form.Set("Email", email)
	form.Set("Password", password)

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected sign-in status %d, got %d", http.StatusOK, rr.Code)
	}

	for _, cookie := range rr.Result().Cookies() {
		if cookie.Name == cookiex.SessionCookieName() {
			return cookie
		}
	}

	t.Fatalf("expected session cookie %q", cookiex.SessionCookieName())
	return nil
}

func createTenantWithPasskeyPolicy(
	t testing.TB,
	mainDB *sqlx.MainDB,
	name string,
	enforcePasskeys bool,
	isInitialized bool,
) *entmain.Tenant {
	t.Helper()

	now := time.Now()
	tenantCreate := mainDB.ReadWriteConn.Tenant.Create().
		SetName(name).
		SetCountry(country.Unknown).
		SetPlan(plan.Unknown).
		SetTermsOfServiceAccepted(now).
		SetPrivacyPolicyAccepted(now).
		SetPasskeyAuthEnforced(enforcePasskeys)
	if isInitialized {
		tenantCreate = tenantCreate.SetInitializedAt(now)
	}

	return tenantCreate.SaveX(context.Background())
}

func assignAccountToTenant(
	t testing.TB,
	mainDB *sqlx.MainDB,
	tenantID int64,
	accountID int64,
	role tenantrole.TenantRole,
	isDefault bool,
) {
	t.Helper()

	tenantAccountAssignmentCreate := mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(tenantID).
		SetAccountID(accountID).
		SetRole(role)
	if isDefault {
		tenantAccountAssignmentCreate = tenantAccountAssignmentCreate.SetIsDefault(true)
	}

	tenantAccountAssignmentCreate.SaveX(context.Background())
}

func TestSignInCmdSetsSessionAndRedirect(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "user@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)
	previousLogin := time.Now().Add(-time.Hour).Truncate(time.Second)
	harness.mainDB.ReadWriteConn.Account.Update().
		Where(account.EmailEQ(entx.NewCIText(email))).
		SetLastLoginAt(previousLogin).
		ExecX(context.Background())
	harness.mainDB.ReadWriteConn.Account.Update().
		Where(account.EmailEQ(entx.NewCIText(email))).
		SetRole(mainrole.Admin).
		ExecX(context.Background())

	form := url.Values{}
	form.Set("Email", email)
	form.Set("Password", password)

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	if redirect := rr.Header().Get("HX-Redirect"); redirect != route.Dashboard() {
		t.Fatalf("expected redirect %q, got %q", route.Dashboard(), redirect)
	}
	resp := rr.Result()
	cookies := resp.Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie, got none")
	}

	hasSessionCookie := false
	for _, cookie := range cookies {
		if cookie.Name == cookiex.SessionCookieName() {
			hasSessionCookie = true
			break
		}
	}

	if !hasSessionCookie {
		t.Fatalf("expected cookie %q", cookiex.SessionCookieName())
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().CountX(context.Background())
	if sessionCount != 1 {
		t.Fatalf("expected 1 session, got %d", sessionCount)
	}

	accountx := harness.mainDB.ReadOnlyConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())
	if accountx.LastLoginAt == nil {
		t.Fatal("expected successful sign-in to record the last login")
	}
	if !accountx.LastLoginAt.After(previousLogin) {
		t.Fatalf("expected successful sign-in to advance last login past %s, got %s", previousLogin, accountx.LastLoginAt)
	}
}

func TestChangeAndRemovePassphraseUseRequestTransaction(t *testing.T) {
	harness := newActionTestHarness(t)
	const (
		email      = "passphrase-admin@example.com"
		password   = "supersecret"
		passphrase = "application-passphrase"
	)
	createAccountWithRole(t, harness.mainDB, email, password, mainrole.Admin)
	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	changeForm := url.Values{}
	changeForm.Set("NewPassphrase", passphrase)
	changeForm.Set("ConfirmNewPassphrase", passphrase)
	changeForm.Set(auth.IdentityConfirmationFieldName, password)
	changeReq := httptest.NewRequest(
		http.MethodPost,
		"/-/admin/change-passphrase-cmd",
		strings.NewReader(changeForm.Encode()),
	)
	changeReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	changeReq.Header.Set("HX-Request", "true")
	changeReq.AddCookie(sessionCookie)
	changeRR := httptest.NewRecorder()

	harness.router.ServeHTTP(changeRR, changeReq)

	if changeRR.Code != http.StatusOK {
		t.Fatalf("expected change status %d, got %d", http.StatusOK, changeRR.Code)
	}
	configAfterChange := harness.mainDB.ReadOnlyConn.SystemConfig.Query().FirstX(context.Background())
	if !configAfterChange.IsIdentityEncryptedWithPassphrase {
		t.Fatal("expected passphrase protection after changing passphrase")
	}

	removeForm := url.Values{}
	removeForm.Set("CurrentPassphrase", passphrase)
	removeReq := httptest.NewRequest(
		http.MethodPost,
		"/-/admin/remove-passphrase-cmd",
		strings.NewReader(removeForm.Encode()),
	)
	removeReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	removeReq.Header.Set("HX-Request", "true")
	removeReq.AddCookie(sessionCookie)
	removeRR := httptest.NewRecorder()

	harness.router.ServeHTTP(removeRR, removeReq)

	if removeRR.Code != http.StatusOK {
		t.Fatalf("expected remove status %d, got %d", http.StatusOK, removeRR.Code)
	}
	configAfterRemove := harness.mainDB.ReadOnlyConn.SystemConfig.Query().FirstX(context.Background())
	if configAfterRemove.IsIdentityEncryptedWithPassphrase {
		t.Fatal("expected passphrase protection to be removed")
	}
}

func TestAuthenticatedRootRedirectsToDashboard(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "root-redirect@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())
	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Root Redirect Tenant", false, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.Owner, true)

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(sessionCookie)

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected status %d, got %d", http.StatusSeeOther, rr.Code)
	}
	if location := rr.Header().Get("Location"); location != route.Dashboard() {
		t.Fatalf("expected redirect location %q, got %q", route.Dashboard(), location)
	}
}

func TestSignInCmdRejectsWrongPassword(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "wrong-password@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)
	previousLogin := time.Now().Add(-time.Hour).Truncate(time.Second)
	harness.mainDB.ReadWriteConn.Account.Update().
		Where(account.EmailEQ(entx.NewCIText(email))).
		SetLastLoginAt(previousLogin).
		ExecX(context.Background())

	form := url.Values{}
	form.Set("Email", email)
	form.Set("Password", "not-the-password")

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	if redirect := rr.Header().Get("HX-Redirect"); redirect != "" {
		t.Fatalf("expected no redirect, got %q", redirect)
	}

	if !strings.Contains(rr.Body.String(), "Invalid credentials. Please try again.") {
		t.Fatalf("expected invalid-credentials hint in response body, got: %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `role="alert"`) {
		t.Fatalf("expected the hint to be shown as an error, got: %s", rr.Body.String())
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().CountX(context.Background())
	if sessionCount != 0 {
		t.Fatalf("expected 0 sessions, got %d", sessionCount)
	}

	accountx := harness.mainDB.ReadOnlyConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())
	if accountx.LastLoginAt == nil || !accountx.LastLoginAt.Equal(previousLogin) {
		t.Fatalf("expected failed sign-in to preserve last login %s, got %v", previousLogin, accountx.LastLoginAt)
	}
}

func TestSignInCmdDoesNotEnumerateMissingAccount(t *testing.T) {
	harness := newActionTestHarness(t)

	form := url.Values{}
	form.Set("Email", "missing-account@example.com")
	form.Set("Password", "not-the-password")

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	body := rr.Body.String()
	if !strings.Contains(body, "Invalid credentials. Please try again.") {
		t.Fatalf("expected invalid-credentials hint in response body, got: %s", body)
	}
	if !strings.Contains(body, `role="alert"`) {
		t.Fatalf("expected the hint to be shown as an error, got: %s", body)
	}
	if strings.Contains(body, "Found no account for this email address.") {
		t.Fatal("response leaked account existence")
	}
}

func TestSignInCmdRateLimitedByIP(t *testing.T) {
	harness := newActionTestHarness(t)

	for qi := 0; qi < 20; qi++ {
		form := url.Values{}
		form.Set("Email", fmt.Sprintf("missing-ip-%d@example.com", qi))
		form.Set("Password", "wrong-password")

		req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.RemoteAddr = "198.51.100.20:1234"

		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("warm-up request %d expected status %d, got %d", qi, http.StatusOK, rr.Code)
		}
	}

	blockedForm := url.Values{}
	blockedForm.Set("Email", "missing-ip-blocked@example.com")
	blockedForm.Set("Password", "wrong-password")

	blockedReq := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(blockedForm.Encode()))
	blockedReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	blockedReq.Header.Set("HX-Request", "true")
	blockedReq.RemoteAddr = "198.51.100.20:1234"

	blockedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(blockedRR, blockedReq)

	if blockedRR.Code != http.StatusTooManyRequests {
		t.Fatalf("expected status %d, got %d", http.StatusTooManyRequests, blockedRR.Code)
	}
}

func TestSignInCmdRateLimitedByEmail(t *testing.T) {
	harness := newActionTestHarness(t)

	for qi := 0; qi < 8; qi++ {
		form := url.Values{}
		form.Set("Email", "missing-email-rate-limit@example.com")
		form.Set("Password", "wrong-password")

		req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1234", qi+1)

		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)

		// Quick retries are refused like those for an existing account, without extending the cooldown.
		expectedStatus := http.StatusUnauthorized
		if qi == 0 {
			expectedStatus = http.StatusOK
		}
		if rr.Code != expectedStatus {
			t.Fatalf("warm-up request %d expected status %d, got %d", qi, expectedStatus, rr.Code)
		}
	}

	blockedForm := url.Values{}
	blockedForm.Set("Email", "missing-email-rate-limit@example.com")
	blockedForm.Set("Password", "wrong-password")

	blockedReq := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(blockedForm.Encode()))
	blockedReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	blockedReq.Header.Set("HX-Request", "true")
	blockedReq.RemoteAddr = "203.0.113.10:9999"

	blockedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(blockedRR, blockedReq)

	if blockedRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, blockedRR.Code)
	}
}

func TestSignInCmdRejectsPasswordWhenPasskeyEnabled(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "passkey-user@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	accountx.Update().SetPasskeyLoginEnabled(true).SaveX(context.Background())

	form := url.Values{}
	form.Set("Email", email)
	form.Set("Password", password)

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rr.Code)
	}

	if !strings.Contains(rr.Body.String(), "Passkey sign-in is required for this account.") {
		t.Fatalf("expected passkey-required hint in response body, got: %s", rr.Body.String())
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().CountX(context.Background())
	if sessionCount != 0 {
		t.Fatalf("expected 0 sessions, got %d", sessionCount)
	}
	updatedAccountx := harness.mainDB.ReadOnlyConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	if updatedAccountx.LastLoginAt != nil {
		t.Fatalf("expected rejected passkey-required sign-in to leave last login unset, got %s", updatedAccountx.LastLoginAt)
	}
}

func TestResetPasswordCmdDoesNotEnumerateMissingAccount(t *testing.T) {
	harness := newActionTestHarness(t)
	enableMailsForTest(t, harness)

	createAccount(t, harness.mainDB, "known-account@example.com", "supersecret")

	baseMailCount := harness.mainDB.ReadWriteConn.Mail.Query().CountX(context.Background())

	missingForm := url.Values{}
	missingForm.Set("Email", "missing-account@example.com")

	missingReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/reset-password-cmd",
		strings.NewReader(missingForm.Encode()),
	)
	missingReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	missingReq.Header.Set("HX-Request", "true")

	missingRR := httptest.NewRecorder()
	harness.router.ServeHTTP(missingRR, missingReq)

	if missingRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, missingRR.Code)
	}

	missingBody := missingRR.Body.String()
	if strings.Contains(missingBody, "Account not found") {
		t.Fatal("response leaked account existence")
	}
	if !strings.Contains(missingBody, "If an account with this email exists") {
		t.Fatalf("expected generic confirmation in response body, got: %s", missingBody)
	}

	afterMissingMailCount := harness.mainDB.ReadWriteConn.Mail.Query().CountX(context.Background())
	if afterMissingMailCount != baseMailCount {
		t.Fatalf("expected no new mails for missing account, got %d", afterMissingMailCount-baseMailCount)
	}

	existingForm := url.Values{}
	existingForm.Set("Email", "known-account@example.com")

	existingReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/reset-password-cmd",
		strings.NewReader(existingForm.Encode()),
	)
	existingReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	existingReq.Header.Set("HX-Request", "true")

	existingRR := httptest.NewRecorder()
	harness.router.ServeHTTP(existingRR, existingReq)

	if existingRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, existingRR.Code)
	}

	existingBody := existingRR.Body.String()
	if !strings.Contains(existingBody, "If an account with this email exists") {
		t.Fatalf("expected generic confirmation in response body, got: %s", existingBody)
	}

	afterExistingMailCount := harness.mainDB.ReadWriteConn.Mail.Query().CountX(context.Background())
	if afterExistingMailCount != baseMailCount+1 {
		t.Fatalf("expected 1 new mail for existing account, got %d", afterExistingMailCount-baseMailCount)
	}
}

func TestResetPasswordCmdRateLimitedByIP(t *testing.T) {
	harness := newActionTestHarness(t)
	enableMailsForTest(t, harness)

	for qi := 0; qi < 10; qi++ {
		form := url.Values{}
		form.Set("Email", fmt.Sprintf("missing-reset-ip-%d@example.com", qi))

		req := httptest.NewRequest(http.MethodPost, "/-/auth/reset-password-cmd", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.RemoteAddr = "198.51.100.40:1234"

		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("warm-up request %d expected status %d, got %d", qi, http.StatusOK, rr.Code)
		}
	}

	blockedForm := url.Values{}
	blockedForm.Set("Email", "missing-reset-ip-blocked@example.com")

	blockedReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/reset-password-cmd",
		strings.NewReader(blockedForm.Encode()),
	)
	blockedReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	blockedReq.Header.Set("HX-Request", "true")
	blockedReq.RemoteAddr = "198.51.100.40:1234"

	blockedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(blockedRR, blockedReq)

	if blockedRR.Code != http.StatusTooManyRequests {
		t.Fatalf("expected status %d, got %d", http.StatusTooManyRequests, blockedRR.Code)
	}
}

func TestResetPasswordCmdRateLimitedByEmail(t *testing.T) {
	harness := newActionTestHarness(t)
	enableMailsForTest(t, harness)

	for qi := 0; qi < 3; qi++ {
		form := url.Values{}
		form.Set("Email", "missing-reset-email@example.com")

		req := httptest.NewRequest(http.MethodPost, "/-/auth/reset-password-cmd", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.RemoteAddr = fmt.Sprintf("203.0.113.%d:5678", qi+1)

		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("warm-up request %d expected status %d, got %d", qi, http.StatusOK, rr.Code)
		}
	}

	blockedForm := url.Values{}
	blockedForm.Set("Email", "missing-reset-email@example.com")

	blockedReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/reset-password-cmd",
		strings.NewReader(blockedForm.Encode()),
	)
	blockedReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	blockedReq.Header.Set("HX-Request", "true")
	blockedReq.RemoteAddr = "203.0.113.200:5678"

	blockedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(blockedRR, blockedReq)

	if blockedRR.Code != http.StatusTooManyRequests {
		t.Fatalf("expected status %d, got %d", http.StatusTooManyRequests, blockedRR.Code)
	}
}

func TestPasskeySignInFinishCmdRejectsInvalidCredential(t *testing.T) {
	harness := newActionTestHarness(t)

	beginReq := httptest.NewRequest(
		http.MethodPost,
		"http://localhost/-/auth/passkey-sign-in-begin-cmd",
		nil,
	)
	beginReq.Host = "localhost"
	beginReq.Header.Set("HX-Request", "true")

	beginRR := httptest.NewRecorder()
	harness.router.ServeHTTP(beginRR, beginReq)

	if beginRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, beginRR.Code)
	}

	var beginPayload struct {
		ChallengeID string `json:"challengeId"`
	}
	if err := json.Unmarshal(beginRR.Body.Bytes(), &beginPayload); err != nil {
		t.Fatalf("expected valid json response: %v", err)
	}
	if beginPayload.ChallengeID == "" {
		t.Fatal("expected challenge id in response")
	}

	finishReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-sign-in-finish-cmd",
		strings.NewReader(fmt.Sprintf(`{"challengeId":%q,"credential":{}}`, beginPayload.ChallengeID)),
	)
	finishReq.Header.Set("Content-Type", "application/json")
	finishReq.Header.Set("Accept", "application/json")
	finishReq.Header.Set("HX-Request", "true")

	finishRR := httptest.NewRecorder()
	harness.router.ServeHTTP(finishRR, finishReq)

	if finishRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, finishRR.Code)
	}
	if contentType := finishRR.Header().Get("Content-Type"); contentType != "application/json" {
		t.Fatalf("expected JSON content type, got %q", contentType)
	}
	var errorPayload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(finishRR.Body.Bytes(), &errorPayload); err != nil {
		t.Fatalf("expected valid JSON error response: %v", err)
	}
	if errorPayload.Message != "Invalid passkey sign-in." {
		t.Fatalf("expected invalid passkey error, got %q", errorPayload.Message)
	}

	replayReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-sign-in-finish-cmd",
		strings.NewReader(fmt.Sprintf(`{"challengeId":%q,"credential":{}}`, beginPayload.ChallengeID)),
	)
	replayReq.Header.Set("Content-Type", "application/json")
	replayReq.Header.Set("HX-Request", "true")

	replayRR := httptest.NewRecorder()
	harness.router.ServeHTTP(replayRR, replayReq)

	if replayRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected replay status %d, got %d", http.StatusUnauthorized, replayRR.Code)
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().CountX(context.Background())
	if sessionCount != 0 {
		t.Fatalf("expected 0 sessions, got %d", sessionCount)
	}
}

func TestSignOutCmdInvalidatesSessionAndDeletesSessionRow(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "signout@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	beforeCount := harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.Value(sessionmodel.HashValue(sessionCookie.Value))).
		CountX(context.Background())
	if beforeCount != 1 {
		t.Fatalf("expected 1 session row before sign out, got %d", beforeCount)
	}

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-out-cmd", nil)
	req.AddCookie(sessionCookie)
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}
	if redirect := rr.Header().Get("HX-Redirect"); redirect != "/" {
		t.Fatalf("expected redirect %q, got %q", "/", redirect)
	}

	afterCount := harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.Value(sessionmodel.HashValue(sessionCookie.Value))).
		CountX(context.Background())
	if afterCount != 0 {
		t.Fatalf("expected 0 session rows after sign out, got %d", afterCount)
	}
}

func TestRenamePasskeyCmdUpdatesOwnCredential(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "rename-own@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())

	credentialx := harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("test-credential-id-rename-own")).
		SetCredentialJSON([]byte(`{"id":"credential-rename-own"}`)).
		SetName("Old Name").
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	form := url.Values{}
	form.Set("PasskeyID", credentialx.PublicID.String())
	form.Set("Name", "New Name")

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/rename-passkey-cmd",
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(sessionCookie)

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	renamedCredentialx := harness.mainDB.ReadWriteConn.PasskeyCredential.GetX(context.Background(), credentialx.ID)
	if renamedCredentialx.Name != "New Name" {
		t.Fatalf("expected credential name %q, got %q", "New Name", renamedCredentialx.Name)
	}
}

func TestRenamePasskeyCmdRejectsForeignCredential(t *testing.T) {
	harness := newActionTestHarness(t)

	ownerEmail := "rename-owner@example.com"
	attackerEmail := "rename-attacker@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, ownerEmail, password)
	createAccount(t, harness.mainDB, attackerEmail, password)

	ownerAccountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(ownerEmail))).
		OnlyX(context.Background())

	ownerCredentialx := harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(ownerAccountx.ID).
		SetCredentialID([]byte("test-credential-id-rename-foreign")).
		SetCredentialJSON([]byte(`{"id":"credential-rename-foreign"}`)).
		SetName("Owner Key").
		SaveX(context.Background())

	attackerSessionCookie := signInAndGetSessionCookie(t, harness, attackerEmail, password)

	form := url.Values{}
	form.Set("PasskeyID", ownerCredentialx.PublicID.String())
	form.Set("Name", "Hacked Name")

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/rename-passkey-cmd",
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(attackerSessionCookie)

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rr.Code)
	}

	ownerCredentialAfterx := harness.mainDB.ReadWriteConn.PasskeyCredential.GetX(context.Background(), ownerCredentialx.ID)
	if ownerCredentialAfterx.Name != "Owner Key" {
		t.Fatalf("expected credential name %q, got %q", "Owner Key", ownerCredentialAfterx.Name)
	}
}

func TestDeletePasskeyCmdRejectsRemovingLastPasskeyWhenTenantRequiresPasskeys(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "delete-last-required@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())
	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Required Tenant", true, false)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.Owner, true)

	credentialx := harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("test-credential-id-delete-last-required")).
		SetCredentialJSON([]byte(`{"id":"credential-delete-last-required"}`)).
		SetName("Only Passkey").
		SaveX(context.Background())

	form := url.Values{}
	form.Set("PasskeyID", credentialx.PublicID.String())

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/delete-passkey-cmd",
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(sessionCookie)

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rr.Code)
	}

	remainingCount := harness.mainDB.ReadWriteConn.PasskeyCredential.Query().
		Where(passkeycredential.AccountID(accountx.ID)).
		CountX(context.Background())
	if remainingCount != 1 {
		t.Fatalf("expected 1 remaining passkey, got %d", remainingCount)
	}
}

func TestClearPasskeysCmdRemovesCredentialsAndDisablesPasskeyLogin(t *testing.T) {
	harness := newPasskeyTestHarness(t)

	email := "clear-passkeys@example.com"
	createAccount(t, harness.mainDB, email, identityTestPassword)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, email, identityTestPassword)
	device := storedPasskeyTestDevice(t, harness, accountx.ID)
	device.cookies[sessionCookie.Name] = sessionCookie.Value
	createUnusablePasskeyForTest(t, harness, accountx.ID)

	rr := device.post(
		"/-/auth/clear-passkeys-cmd", "/", confirmedFormWith(nil, device.identityConfirmation()),
	)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	remainingCredentials := harness.mainDB.ReadWriteConn.PasskeyCredential.Query().
		Where(passkeycredential.AccountID(accountx.ID)).
		CountX(context.Background())
	if remainingCredentials != 0 {
		t.Fatalf("expected 0 passkey credentials, got %d", remainingCredentials)
	}

	updatedAccountx := harness.mainDB.ReadWriteConn.Account.GetX(context.Background(), accountx.ID)
	if updatedAccountx.PasskeyLoginEnabled {
		t.Fatal("expected passkey login to be disabled")
	}
	if updatedAccountx.PasskeyRecoveryCodeSalt != "" {
		t.Fatalf("expected empty passkey recovery code salt, got %q", updatedAccountx.PasskeyRecoveryCodeSalt)
	}
	if len(updatedAccountx.PasskeyRecoveryCodeHashes) != 0 {
		t.Fatalf("expected no passkey recovery code hashes, got %d", len(updatedAccountx.PasskeyRecoveryCodeHashes))
	}
}

func TestPasskeyRecoverySignInCmdConsumesRecoveryCode(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "recovery-user@example.com"
	password := "supersecret"
	recoveryCode := "ABCD-2345"
	createAccount(t, harness.mainDB, email, password)

	salt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}

	normalizedCode := strings.ToUpper(strings.ReplaceAll(recoveryCode, "-", ""))
	recoveryCodeHash := accountutil.PasswordHash(normalizedCode, salt)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	// SaaS mode requires an active organization for every sign-in method.
	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Recovery tenant", false, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.User, true)
	accountx.Update().
		SetPasskeyLoginEnabled(true).
		SetPasskeyRecoveryCodeSalt(salt).
		SetPasskeyRecoveryCodeHashes([]string{recoveryCodeHash}).
		SaveX(context.Background())

	form := url.Values{}
	form.Set("Email", email)
	form.Set("BackupCode", recoveryCode)

	req := httptest.NewRequest(http.MethodPost, "/-/auth/passkey-recovery-sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	if redirect := rr.Header().Get("HX-Redirect"); redirect != route.Dashboard() {
		t.Fatalf("expected redirect %q, got %q", route.Dashboard(), redirect)
	}
	updatedLogin := harness.mainDB.ReadOnlyConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background()).LastLoginAt
	if updatedLogin == nil {
		t.Fatal("expected successful recovery sign-in to record last login")
	}

	updatedAccountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	if len(updatedAccountx.PasskeyRecoveryCodeHashes) != 0 {
		t.Fatalf("expected recovery code to be consumed, hashes left: %d", len(updatedAccountx.PasskeyRecoveryCodeHashes))
	}

	form2 := url.Values{}
	form2.Set("Email", email)
	form2.Set("BackupCode", recoveryCode)

	req2 := httptest.NewRequest(http.MethodPost, "/-/auth/passkey-recovery-sign-in-cmd", strings.NewReader(form2.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req2.Header.Set("HX-Request", "true")

	rr2 := httptest.NewRecorder()
	harness.router.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected status %d on second use, got %d", http.StatusTooManyRequests, rr2.Code)
	}
}

func TestPasskeyRecoverySignInCmdRejectsInvalidRecoveryCode(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "invalid-recovery@example.com"
	password := "supersecret"
	recoveryCode := "ABCD-2345"
	createAccount(t, harness.mainDB, email, password)

	salt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}

	normalizedCode := strings.ToUpper(strings.ReplaceAll(recoveryCode, "-", ""))
	recoveryCodeHash := accountutil.PasswordHash(normalizedCode, salt)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	// SaaS mode requires an active organization for every sign-in method.
	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Recovery tenant", false, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.User, true)
	accountx.Update().
		SetPasskeyLoginEnabled(true).
		SetPasskeyRecoveryCodeSalt(salt).
		SetPasskeyRecoveryCodeHashes([]string{recoveryCodeHash}).
		SaveX(context.Background())

	form := url.Values{}
	form.Set("Email", email)
	form.Set("BackupCode", "WRNG-0000")

	req := httptest.NewRequest(http.MethodPost, "/-/auth/passkey-recovery-sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rr.Code)
	}

	sessionCount := harness.mainDB.ReadWriteConn.Session.Query().CountX(context.Background())
	if sessionCount != 0 {
		t.Fatalf("expected 0 sessions, got %d", sessionCount)
	}
	if mailCount := harness.mainDB.ReadWriteConn.Mail.Query().CountX(context.Background()); mailCount != 0 {
		t.Fatalf("expected a rejected backup code to send no mail, got %d", mailCount)
	}
}

// Signing in with a backup code notifies the account owner, who may not have been the one signing in.
func TestPasskeyRecoverySignInCmdNotifiesAccountOwnerByEmail(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "notified-recovery@example.com"
	createAccount(t, harness.mainDB, email, "supersecret")

	salt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}
	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	// SaaS mode requires an active organization for every sign-in method.
	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Recovery tenant", false, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.User, true)
	accountx.Update().
		SetPasskeyLoginEnabled(true).
		SetPasskeyRecoveryCodeSalt(salt).
		SetPasskeyRecoveryCodeHashes([]string{
			accountutil.PasswordHash("ABCD2345", salt),
			accountutil.PasswordHash("EFGH6789", salt),
		}).
		SaveX(context.Background())

	form := url.Values{}
	form.Set("Email", email)
	form.Set("BackupCode", "ABCD-2345")
	req := httptest.NewRequest(http.MethodPost, "/-/auth/passkey-recovery-sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	mails := harness.mainDB.ReadWriteConn.Mail.Query().
		Where(mail.HasReceiverWith(account.ID(accountx.ID))).
		AllX(context.Background())
	if len(mails) != 1 {
		t.Fatalf("expected one mail to the account owner, got %d", len(mails))
	}
	if mails[0].Subject != "Backup code used to sign in" {
		t.Fatalf("expected backup code notification, got subject %q", mails[0].Subject)
	}
	for _, body := range []string{mails[0].Body, mails[0].HTMLBody} {
		for _, want := range []string{"1 backup code left", "regenerate your backup codes"} {
			if !strings.Contains(body, want) {
				t.Errorf("expected notification to contain %q; body:\n%s", want, body)
			}
		}
		if strings.Contains(body, "ABCD") || strings.Contains(body, "EFGH") {
			t.Errorf("expected notification to contain no backup code; body:\n%s", body)
		}
	}
}

func TestSignInCmdAllowsBootstrapWhenTenantRequiresPasskeyAndNoPasskeyExists(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "tenant-passkey-user@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())

	tenantRequired := createTenantWithPasskeyPolicy(t, harness.mainDB, "Required Tenant", true, false)
	tenantOptional := createTenantWithPasskeyPolicy(t, harness.mainDB, "Optional Tenant", false, false)

	assignAccountToTenant(t, harness.mainDB, tenantRequired.ID, accountx.ID, tenantrole.Owner, true)
	assignAccountToTenant(t, harness.mainDB, tenantOptional.ID, accountx.ID, tenantrole.Owner, false)

	form := url.Values{}
	form.Set("Email", email)
	form.Set("Password", password)

	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	if redirect := rr.Header().Get("HX-Redirect"); redirect != route.Dashboard() {
		t.Fatalf("expected redirect %q, got %q", route.Dashboard(), redirect)
	}

	var sessionCookie *http.Cookie
	for _, cookie := range rr.Result().Cookies() {
		if cookie.Name == cookiex.SessionCookieName() {
			sessionCookie = cookie
			break
		}
	}
	if sessionCookie == nil {
		t.Fatalf("expected session cookie %q", cookiex.SessionCookieName())
	}

	sessionx := harness.mainDB.ReadWriteConn.Session.Query().Where(
		session.Value(sessionmodel.HashValue(sessionCookie.Value)),
	).OnlyX(context.Background())
	if !sessionx.IsTemporarySession {
		t.Fatal("expected bootstrap sign-in to create temporary setup session")
	}
}

func TestTemporarySetupSessionExpiresAtDeletableAt(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "expired-setup-session@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())

	tenantRequired := createTenantWithPasskeyPolicy(t, harness.mainDB, "Required Tenant", true, false)
	assignAccountToTenant(t, harness.mainDB, tenantRequired.ID, accountx.ID, tenantrole.Owner, true)

	form := url.Values{}
	form.Set("Email", email)
	form.Set("Password", password)

	signInReq := httptest.NewRequest(http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()))
	signInReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	signInReq.Header.Set("HX-Request", "true")

	signInRR := httptest.NewRecorder()
	harness.router.ServeHTTP(signInRR, signInReq)

	if signInRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, signInRR.Code)
	}

	var sessionCookie *http.Cookie
	for _, cookie := range signInRR.Result().Cookies() {
		if cookie.Name == cookiex.SessionCookieName() {
			sessionCookie = cookie
			break
		}
	}
	if sessionCookie == nil {
		t.Fatalf("expected session cookie %q", cookiex.SessionCookieName())
	}

	harness.mainDB.ReadWriteConn.Session.Update().
		Where(session.Value(sessionmodel.HashValue(sessionCookie.Value))).
		SetDeletableAt(time.Now().Add(-time.Minute)).
		ExecX(context.Background())

	req := httptest.NewRequest(http.MethodPost, "/-/dashboard/dashboard-cards-partial", nil)
	req.AddCookie(sessionCookie)
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rr.Code)
	}
}

func TestSetupSessionBlocksNonPasskeyPathsUntilEnrollment(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "tenant-passkey-setup-restricted@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())

	tenantRequired := createTenantWithPasskeyPolicy(t, harness.mainDB, "Required Tenant", true, false)
	assignAccountToTenant(t, harness.mainDB, tenantRequired.ID, accountx.ID, tenantrole.Owner, true)

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	blockedReq := httptest.NewRequest(http.MethodPost, "/-/dashboard/toggle-tenant-passkey-enforcement-cmd", nil)
	blockedReq.AddCookie(sessionCookie)
	blockedReq.Header.Set("HX-Request", "true")

	blockedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(blockedRR, blockedReq)

	if blockedRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, blockedRR.Code)
	}
	if redirect := blockedRR.Header().Get("HX-Redirect"); redirect != route.Dashboard() {
		t.Fatalf("expected redirect %q, got %q", route.Dashboard(), redirect)
	}

	allowedReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-register-begin-cmd",
		strings.NewReader(`{"identityConfirmation":"supersecret"}`),
	)
	allowedReq.AddCookie(sessionCookie)
	allowedReq.Header.Set("HX-Request", "true")

	allowedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(allowedRR, allowedReq)

	if allowedRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, allowedRR.Code)
	}

	dashboardCardsReq := httptest.NewRequest(http.MethodPost, "/-/dashboard/dashboard-cards-partial", nil)
	dashboardCardsReq.AddCookie(sessionCookie)
	dashboardCardsReq.Header.Set("HX-Request", "true")

	dashboardCardsRR := httptest.NewRecorder()
	harness.router.ServeHTTP(dashboardCardsRR, dashboardCardsReq)

	if dashboardCardsRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, dashboardCardsRR.Code)
	}

	body := dashboardCardsRR.Body.String()
	if !strings.Contains(body, "Passkey setup required") {
		t.Fatalf("expected passkey setup card headline, body was: %s", body)
	}
	if !strings.Contains(body, "Register passkey") {
		t.Fatalf("expected register passkey action on limited dashboard, body was: %s", body)
	}
	if !strings.Contains(body, "Your organization requires passkey sign-in. Register a passkey to continue.") {
		t.Fatalf("expected setup explanation on passkey card, body was: %s", body)
	}
	if strings.Contains(body, "Delete account") {
		t.Fatalf("expected limited dashboard to hide account management actions, body was: %s", body)
	}
}

func TestToggleTenantPasskeyEnforcementCmdUpdatesTenantPolicyForOwner(t *testing.T) {
	harness := newPasskeyTestHarness(t)

	email := "tenant-owner@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())

	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Owner Tenant", false, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.Owner, true)

	initTenantDB(t, harness, tenantx)

	device := registeredPasskeyTestDevice(t, harness, accountx.ID)
	sessionCookie := &http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: device.cookies[cookiex.SessionCookieName()],
	}

	form := url.Values{}
	form.Set("TenantID", tenantx.PublicID.String())
	form.Set("EnforcePasskeys", "true")
	form.Set(auth.IdentityConfirmationFieldName, device.identityConfirmation())

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/dashboard/toggle-tenant-passkey-enforcement-cmd",
		strings.NewReader(form.Encode()),
	)
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	if trigger := rr.Header().Get("HX-Trigger"); !strings.Contains(trigger, "accountUpdated") {
		t.Fatalf("expected HX-Trigger to include accountUpdated, got %q", trigger)
	}

	updatedTenantx := harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantx.ID)
	if !updatedTenantx.PasskeyAuthEnforced {
		t.Fatal("expected tenant passkey enforcement to be enabled")
	}
}

func TestToggleTenantPasskeyEnforcementCmdRejectsNonOwner(t *testing.T) {
	harness := newActionTestHarness(t)

	ownerEmail := "owner@example.com"
	memberEmail := "member@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, ownerEmail, password)
	createAccount(t, harness.mainDB, memberEmail, password)

	ownerAccountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(ownerEmail))).OnlyX(context.Background())
	memberAccountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(memberEmail))).OnlyX(context.Background())

	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Shared Tenant", false, false)

	assignAccountToTenant(t, harness.mainDB, tenantx.ID, ownerAccountx.ID, tenantrole.Owner, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, memberAccountx.ID, tenantrole.User, false)

	sessionCookie := signInAndGetSessionCookie(t, harness, memberEmail, password)

	form := url.Values{}
	form.Set("TenantID", tenantx.PublicID.String())
	form.Set("EnforcePasskeys", "true")

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/dashboard/toggle-tenant-passkey-enforcement-cmd",
		strings.NewReader(form.Encode()),
	)
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}

	updatedTenantx := harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantx.ID)
	if updatedTenantx.PasskeyAuthEnforced {
		t.Fatal("expected tenant passkey enforcement to stay disabled")
	}
}

func TestOrganizationSettingsPageOffersPasskeyEnforcementWithConfirmation(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	harness.infra.SetManageTenantsDeleteTenantCmdEndpoint("/-/manage-tenants/delete")
	harness.infra.SetManageTenantsDownloadBackupEndpoint("/-/manage-tenants/download-backup")
	harness.router.RegisterPage(
		route.OrganizationSettingsRoute(),
		harness.actions.Dashboard.OrganizationSettingsPage.Handler,
	)

	email := "tenant-owner-passkey-button@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())

	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Owner Tenant", false, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.Owner, true)

	initTenantDB(t, harness, tenantx)

	device := registeredPasskeyTestDevice(t, harness, accountx.ID)
	sessionCookie := &http.Cookie{
		Name:  cookiex.SessionCookieName(),
		Value: device.cookies[cookiex.SessionCookieName()],
	}

	fetchSettingsPage := func() string {
		req := httptest.NewRequest(
			http.MethodGet,
			route.OrganizationSettings(tenantx.PublicID.String()),
			nil,
		)
		req.AddCookie(sessionCookie)

		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
		}

		return rr.Body.String()
	}

	// The dialog explains the consequences and holds the values and the passkey confirmation.
	requireDialog := func(enforcePasskeys, want string) {
		t.Helper()
		dialog := device.post(
			harness.actions.Dashboard.ToggleTenantPasskeyEnforcementCmd.FormEndpoint()+"?wrapper=dialog",
			route.OrganizationSettings(tenantx.PublicID.String()),
			url.Values{
				"TenantID":        {tenantx.PublicID.String()},
				"EnforcePasskeys": {enforcePasskeys},
			},
		)
		requireSSOStatus(t, dialog, http.StatusOK)
		for _, wanted := range []string{want, "data-passkey-proof", tenantx.PublicID.String()} {
			if !strings.Contains(dialog.Body.String(), wanted) {
				t.Errorf("dialog does not contain %q: %s", wanted, dialog.Body.String())
			}
		}
		if !regexp.MustCompile(
			`value="` + enforcePasskeys + `"\s+hidden\s+name="EnforcePasskeys"`,
		).MatchString(dialog.Body.String()) {
			t.Errorf("dialog does not submit EnforcePasskeys=%s: %s", enforcePasskeys, dialog.Body.String())
		}
	}

	bodyDisabled := fetchSettingsPage()
	if !strings.Contains(bodyDisabled, "Delete organization") {
		t.Fatalf("expected delete organization button, body was: %s", bodyDisabled)
	}
	if !strings.Contains(bodyDisabled, "Download backup") {
		t.Fatalf("expected download backup button, body was: %s", bodyDisabled)
	}
	// With the download attribute, browsers drop the page that explains why a backup failed.
	backupLink := regexp.MustCompile(`(?s)<a\s+href="[^"]*download-backup.*?</a>`).FindString(bodyDisabled)
	if backupLink == "" || strings.Contains(backupLink, `download="`) ||
		!strings.Contains(backupLink, `hx-boost="false"`) {
		t.Fatalf("expected a plain link to the backup, got: %s", backupLink)
	}
	if !strings.Contains(bodyDisabled, "Enable passkey enforcement") {
		t.Fatalf("expected enable passkey enforcement button, body was: %s", bodyDisabled)
	}
	requireDialog(
		"true",
		"Enable passkey enforcement for this organization? Members need a passkey to continue, and other sessions without SSO are signed out.",
	)

	form := url.Values{}
	form.Set("TenantID", tenantx.PublicID.String())
	form.Set("EnforcePasskeys", "true")
	form.Set(auth.IdentityConfirmationFieldName, device.identityConfirmation())

	updateReq := httptest.NewRequest(
		http.MethodPost,
		"/-/dashboard/toggle-tenant-passkey-enforcement-cmd",
		strings.NewReader(form.Encode()),
	)
	updateReq.AddCookie(sessionCookie)
	updateReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	updateReq.Header.Set("HX-Request", "true")

	updateRR := httptest.NewRecorder()
	harness.router.ServeHTTP(updateRR, updateReq)

	if updateRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, updateRR.Code)
	}

	bodyEnabled := fetchSettingsPage()
	if !strings.Contains(bodyEnabled, "Disable passkey enforcement") {
		t.Fatalf("expected disable passkey enforcement button, body was: %s", bodyEnabled)
	}
	requireDialog(
		"false",
		"Disable passkey enforcement for this organization? Members can use passwords again if allowed.",
	)
}

func TestPasskeyRegisterBeginCmdRejectsUnauthenticatedRequest(t *testing.T) {
	harness := newActionTestHarness(t)

	unauthenticatedReq := httptest.NewRequest(http.MethodPost, "/-/auth/passkey-register-begin-cmd", nil)
	unauthenticatedReq.Header.Set("HX-Request", "true")

	unauthenticatedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(unauthenticatedRR, unauthenticatedReq)

	if unauthenticatedRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, unauthenticatedRR.Code)
	}
}

func TestPasskeyRegisterBeginCmdAllowsAuthenticatedSession(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "register-passkey-user@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	authenticatedReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-register-begin-cmd",
		strings.NewReader(`{"identityConfirmation":"supersecret"}`),
	)
	authenticatedReq.AddCookie(sessionCookie)
	authenticatedReq.Header.Set("HX-Request", "true")

	authenticatedRR := httptest.NewRecorder()
	harness.router.ServeHTTP(authenticatedRR, authenticatedReq)

	if authenticatedRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, authenticatedRR.Code)
	}

	var payload struct {
		ChallengeID string `json:"challengeId"`
		Options     struct {
			Response struct {
				User struct {
					Name        string `json:"name"`
					DisplayName string `json:"displayName"`
				} `json:"user"`
			} `json:"publicKey"`
		} `json:"options"`
	}

	err := json.Unmarshal(authenticatedRR.Body.Bytes(), &payload)
	if err != nil {
		t.Fatalf("expected valid response json: %v", err)
	}

	if payload.ChallengeID == "" {
		t.Fatal("expected challenge id in response")
	}

	if payload.Options.Response.User.Name != "Test User" {
		t.Fatalf("expected passkey user name %q, got %q", "Test User", payload.Options.Response.User.Name)
	}

	if payload.Options.Response.User.DisplayName != "Test User" {
		t.Fatalf(
			"expected passkey user display name %q, got %q",
			"Test User",
			payload.Options.Response.User.DisplayName,
		)
	}
}

func TestAdminPasskeyRecoveryCmdRequiresPrivilegedRole(t *testing.T) {
	harness := newActionTestHarness(t)

	createAccountWithRole(t, harness.mainDB, "user@example.com", "supersecret", mainrole.User)
	createAccount(t, harness.mainDB, "target@example.com", "supersecret")

	targetAccountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText("target@example.com"))).
		OnlyX(context.Background())

	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(targetAccountx.ID).
		SetCredentialID([]byte("test-credential-id-1")).
		SetCredentialJSON([]byte(`{"id":"credential-1"}`)).
		SetName("Browser Passkey").
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, "user@example.com", "supersecret")

	form := url.Values{}
	form.Set("Email", "target@example.com")

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/admin-passkey-recovery-cmd",
		strings.NewReader(form.Encode()),
	)
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}
}

func TestAdminPasskeyRecoveryCmdReturnsCodesForAdmin(t *testing.T) {
	harness := newActionTestHarness(t)

	createAccountWithRole(t, harness.mainDB, "admin@example.com", "supersecret", mainrole.Admin)
	// The admin does not belong to the organization of the target.
	targetAccountx, _ := signUpAccount(t, harness, "target-admin-recovery@example.com")
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(targetAccountx.ID).
		SetPasskeyLoginEnabled(true).
		ExecX(t.Context())

	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(targetAccountx.ID).
		SetCredentialID([]byte("test-credential-id-2")).
		SetCredentialJSON([]byte(`{"id":"credential-2"}`)).
		SetName("Phone Passkey").
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, "admin@example.com", "supersecret")

	form := url.Values{}
	form.Set("Email", string(rune(160))+"Target-Admin-Recovery@example.com")
	form.Set(auth.IdentityConfirmationFieldName, "supersecret")

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/admin-passkey-recovery-cmd",
		strings.NewReader(form.Encode()),
	)
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var payload struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}

	err := json.Unmarshal(rr.Body.Bytes(), &payload)
	if err != nil {
		t.Fatalf("expected valid json response: %v", err)
	}

	if len(payload.RecoveryCodes) != 10 {
		t.Fatalf("expected 10 recovery codes, got %d", len(payload.RecoveryCodes))
	}

	recoveryCodeRegex := regexp.MustCompile(
		`^[23456789ABCDEFGHJKLMNPQRSTUVWXYZ]{5}(-[23456789ABCDEFGHJKLMNPQRSTUVWXYZ]{5}){3}$`,
	)
	for _, recoveryCode := range payload.RecoveryCodes {
		if !recoveryCodeRegex.MatchString(recoveryCode) {
			t.Fatalf("expected strong recovery code format, got %q", recoveryCode)
		}
	}

	updatedAccountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText("target-admin-recovery@example.com"))).
		OnlyX(context.Background())

	if len(updatedAccountx.PasskeyRecoveryCodeHashes) != 10 {
		t.Fatalf("expected 10 stored recovery code hashes, got %d", len(updatedAccountx.PasskeyRecoveryCodeHashes))
	}

	postVisitorForm(harness, harness.actions.Auth.PasskeyRecoverySignInCmd.Endpoint(), url.Values{
		"Email":      {"target-admin-recovery@example.com"},
		"BackupCode": {payload.RecoveryCodes[0]},
	})
	if !harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.AccountID(targetAccountx.ID)).
		ExistX(t.Context()) {
		t.Fatal("the user cannot sign in with the new backup code")
	}

	// The email of a deleted account can belong to somebody else later.
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(targetAccountx.ID).
		SetDeletedAt(time.Now()).
		ExecX(t.Context())
	req = httptest.NewRequest(http.MethodPost, "/-/auth/admin-passkey-recovery-cmd", strings.NewReader(form.Encode()))
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr = httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("deleted account: expected status %d, got %d", http.StatusBadRequest, rr.Code)
	}
}

func TestPasskeySignInBeginCmdRateLimited(t *testing.T) {
	harness := newActionTestHarness(t)

	now := time.Now()
	for qi := 0; qi < 40; qi++ {
		harness.mainDB.ReadWriteConn.WebAuthnChallenge.Create().
			SetChallengeID(fmt.Sprintf("challenge-%d", qi)).
			SetClientKey("192.0.2.1").
			SetCeremony("authentication").
			SetSessionDataJSON([]byte(`{"challenge":"x"}`)).
			SetExpiresAt(now.Add(5 * time.Minute)).
			SetCreatedAt(now).
			SaveX(context.Background())
	}

	req := httptest.NewRequest(http.MethodPost, "/-/auth/passkey-sign-in-begin-cmd", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("expected status %d, got %d", http.StatusTooManyRequests, rr.Code)
	}
}

func TestPasskeySignInBeginCmdRateLimitScopedByClient(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "http://localhost")
	t.Setenv("SIMPLEDMS_WEBAUTHN_RP_ID", "localhost")

	harness := newActionTestHarness(t)

	for qi := 0; qi < 40; qi++ {
		attackerReq := httptest.NewRequest(http.MethodPost, "http://localhost/-/auth/passkey-sign-in-begin-cmd", nil)
		attackerReq.Host = "localhost"
		attackerReq.RemoteAddr = "198.51.100.10:1234"
		attackerReq.Header.Set("HX-Request", "true")

		attackerRR := httptest.NewRecorder()
		harness.router.ServeHTTP(attackerRR, attackerReq)

		if attackerRR.Code != http.StatusOK {
			t.Fatalf("warm-up request %d expected status %d, got %d", qi, http.StatusOK, attackerRR.Code)
		}
	}

	victimReq := httptest.NewRequest(http.MethodPost, "http://localhost/-/auth/passkey-sign-in-begin-cmd", nil)
	victimReq.Host = "localhost"
	victimReq.RemoteAddr = "203.0.113.10:5678"
	victimReq.Header.Set("HX-Request", "true")

	victimRR := httptest.NewRecorder()
	harness.router.ServeHTTP(victimRR, victimReq)

	if victimRR.Code != http.StatusOK {
		t.Fatalf("expected status %d for a different client, got %d", http.StatusOK, victimRR.Code)
	}
}

// With a limit for all visitors together, a few of them could keep everybody from signing in.
func TestPasskeySignInBeginCmdStaysAvailableWhenOtherClientsAreRateLimited(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "http://localhost")
	t.Setenv("SIMPLEDMS_WEBAUTHN_RP_ID", "localhost")

	harness := newActionTestHarness(t)
	begin := func(remoteAddr string) int {
		req := httptest.NewRequest(http.MethodPost, "http://localhost/-/auth/passkey-sign-in-begin-cmd", nil)
		req.Host = "localhost"
		req.Header.Set("HX-Request", "true")
		req.RemoteAddr = remoteAddr
		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)
		return rr.Code
	}

	for client := range 5 {
		remoteAddr := fmt.Sprintf("198.51.100.%d:4321", client+1)
		attempts := 0
		for begin(remoteAddr) != http.StatusTooManyRequests {
			attempts++
			if attempts > 100 {
				t.Fatalf("client %d was never rate limited", client+1)
			}
		}
	}

	if status := begin("203.0.113.10:5432"); status != http.StatusOK {
		t.Fatalf("expected status %d for another client, got %d", http.StatusOK, status)
	}
}

func TestPasskeyRecoverySignInCmdRateLimited(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "rate-limited-recovery@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	accountx.Update().SetPasskeyLoginEnabled(true).SaveX(context.Background())

	firstReqForm := url.Values{}
	firstReqForm.Set("Email", email)
	firstReqForm.Set("BackupCode", "WRNG-0000")

	firstReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-recovery-sign-in-cmd",
		strings.NewReader(firstReqForm.Encode()),
	)
	firstReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	firstReq.Header.Set("HX-Request", "true")

	firstRR := httptest.NewRecorder()
	harness.router.ServeHTTP(firstRR, firstReq)

	if firstRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected first attempt status %d, got %d", http.StatusUnauthorized, firstRR.Code)
	}

	secondReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-recovery-sign-in-cmd",
		strings.NewReader(firstReqForm.Encode()),
	)
	secondReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	secondReq.Header.Set("HX-Request", "true")

	secondRR := httptest.NewRecorder()
	harness.router.ServeHTTP(secondRR, secondReq)

	if secondRR.Code != http.StatusTooManyRequests {
		t.Fatalf("expected second attempt status %d, got %d", http.StatusTooManyRequests, secondRR.Code)
	}
}

func TestPasskeyRecoverySignInCmdDoesNotEnumerateAccounts(t *testing.T) {
	harness := newActionTestHarness(t)

	createAccount(t, harness.mainDB, "regular-user@example.com", "supersecret")
	createAccount(t, harness.mainDB, "passkey-user@example.com", "supersecret")

	passkeyAccountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText("passkey-user@example.com"))).
		OnlyX(context.Background())
	passkeyAccountx.Update().SetPasskeyLoginEnabled(true).SaveX(context.Background())

	testCases := []struct {
		name  string
		email string
	}{
		{name: "missing-account", email: "missing@example.com"},
		{name: "password-only-account", email: "regular-user@example.com"},
		{name: "wrong-code", email: "passkey-user@example.com"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{}
			form.Set("Email", tc.email)
			form.Set("BackupCode", "WRNG-0000")

			// The limit must not tell either whether the account exists.
			for attempt, wantStatus := range []int{
				http.StatusUnauthorized,
				http.StatusTooManyRequests,
			} {
				req := httptest.NewRequest(
					http.MethodPost,
					"/-/auth/passkey-recovery-sign-in-cmd",
					strings.NewReader(form.Encode()),
				)
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.Header.Set("HX-Request", "true")

				rr := httptest.NewRecorder()
				harness.router.ServeHTTP(rr, req)

				if rr.Code != wantStatus {
					t.Fatalf("attempt %d: expected status %d, got %d", attempt+1, wantStatus, rr.Code)
				}

				body := rr.Body.String()
				if strings.Contains(body, "Account not found") {
					t.Fatal("response leaked account existence")
				}
				if strings.Contains(body, "only available for passkey-enabled accounts") {
					t.Fatal("response leaked passkey enrollment state")
				}
			}
		})
	}
}

/* commented because Redirect was disabled
func TestPasskeySignInBeginCmdRedirectsToCanonicalHost(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "https://app.simpledms.eu")

	harness := newActionTestHarness(t)

	req := httptest.NewRequest(
		http.MethodPost,
		"http://app.simpledms.ch/-/auth/passkey-sign-in-begin-cmd",
		nil,
	)
	req.Host = "app.simpledms.ch"

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected status %d, got %d", http.StatusTemporaryRedirect, rr.Code)
	}

	location := rr.Header().Get("Location")
	if location != "https://app.simpledms.eu/-/auth/passkey-sign-in-begin-cmd" {
		t.Fatalf("expected location %q, got %q", "https://app.simpledms.eu/-/auth/passkey-sign-in-begin-cmd", location)
	}
}
*/

func TestPasskeySignInFinishCmdRejectsUsedChallenge(t *testing.T) {
	harness := newActionTestHarness(t)

	now := time.Now()
	harness.mainDB.ReadWriteConn.WebAuthnChallenge.Create().
		SetChallengeID("used-challenge").
		SetCeremony("authentication").
		SetSessionDataJSON([]byte(`{}`)).
		SetExpiresAt(now.Add(5 * time.Minute)).
		SetUsedAt(now).
		SaveX(context.Background())

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-sign-in-finish-cmd",
		strings.NewReader(`{"challengeId":"used-challenge","credential":{}}`),
	)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rr.Code)
	}
}

func TestRegeneratePasskeyCodesCmdSetsNoStoreCacheHeader(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "regen-cache@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("test-credential-id-cache")).
		SetCredentialJSON([]byte(`{"id":"credential-cache"}`)).
		SetName("Laptop Passkey").
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/regenerate-passkey-codes-cmd",
		strings.NewReader(confirmedForm(nil).Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie)
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	cacheControl := rr.Header().Get("Cache-Control")
	if !strings.Contains(cacheControl, "no-store") {
		t.Fatalf("expected Cache-Control header to contain %q, got %q", "no-store", cacheControl)
	}
}

func TestRegeneratePasskeyCodesCmdReplacesStoredCodes(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "regen-replace@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("test-credential-id-regen-replace")).
		SetCredentialJSON([]byte(`{"id":"credential-regen-replace"}`)).
		SetName("Laptop Passkey").
		SaveX(context.Background())

	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
		SetPasskeyRecoveryCodeSalt("old-salt").
		SetPasskeyRecoveryCodeHashes([]string{"old-hash-1", "old-hash-2"}).
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/regenerate-passkey-codes-cmd",
		strings.NewReader(confirmedForm(nil).Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie)
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var payload struct {
		RecoveryCodesToken string `json:"recoveryCodesToken"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatalf("expected valid json response: %v", err)
	}
	if payload.RecoveryCodesToken == "" {
		t.Fatal("expected recovery codes token")
	}

	updatedAccountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	if updatedAccountx.PasskeyRecoveryCodeSalt == "" || updatedAccountx.PasskeyRecoveryCodeSalt == "old-salt" {
		t.Fatalf("expected regenerated recovery code salt, got %q", updatedAccountx.PasskeyRecoveryCodeSalt)
	}
	if len(updatedAccountx.PasskeyRecoveryCodeHashes) != 10 {
		t.Fatalf("expected 10 stored recovery code hashes, got %d", len(updatedAccountx.PasskeyRecoveryCodeHashes))
	}
	if strings.Join(updatedAccountx.PasskeyRecoveryCodeHashes, ",") == "old-hash-1,old-hash-2" {
		t.Fatal("expected regenerated recovery code hashes to differ from previous hashes")
	}
}

func TestPasskeyRecoverySignInCmdAcceptsRegeneratedRecoveryCode(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "regen-signin@example.com"
	password := "supersecret"
	oldRecoveryCode := "OLD1-2345"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("test-credential-id-regen-signin")).
		SetCredentialJSON([]byte(`{"id":"credential-regen-signin"}`)).
		SetName("Phone Passkey").
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	oldSalt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}
	oldHash := accountutil.PasswordHash(strings.ReplaceAll(oldRecoveryCode, "-", ""), oldSalt)
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
		SetPasskeyRecoveryCodeSalt(oldSalt).
		SetPasskeyRecoveryCodeHashes([]string{oldHash}).
		SaveX(context.Background())

	regenReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/regenerate-passkey-codes-cmd",
		strings.NewReader(confirmedForm(nil).Encode()),
	)
	regenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	regenReq.AddCookie(sessionCookie)
	regenReq.Header.Set("HX-Request", "true")

	regenRR := httptest.NewRecorder()
	harness.router.ServeHTTP(regenRR, regenReq)

	if regenRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, regenRR.Code)
	}
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
		SetPasskeyLoginEnabled(true).
		ExecX(context.Background())

	var regenPayload struct {
		RecoveryCodesToken string `json:"recoveryCodesToken"`
	}
	if err := json.Unmarshal(regenRR.Body.Bytes(), &regenPayload); err != nil {
		t.Fatalf("expected valid json response: %v", err)
	}
	if regenPayload.RecoveryCodesToken == "" {
		t.Fatal("expected recovery codes token")
	}

	dialogForm := url.Values{}
	dialogForm.Set("Token", regenPayload.RecoveryCodesToken)

	dialogReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-recovery-codes-dialog",
		strings.NewReader(dialogForm.Encode()),
	)
	dialogReq.AddCookie(sessionCookie)
	dialogReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	dialogReq.Header.Set("HX-Request", "true")

	dialogRR := httptest.NewRecorder()
	harness.router.ServeHTTP(dialogRR, dialogReq)

	if dialogRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, dialogRR.Code)
	}

	textareaRegex := regexp.MustCompile(`(?s)<textarea[^>]*>(.*?)</textarea>`)
	textareaMatches := textareaRegex.FindStringSubmatch(dialogRR.Body.String())
	if len(textareaMatches) < 2 {
		t.Fatal("expected recovery codes textarea in dialog response")
	}

	recoveryCodesText := htmlstd.UnescapeString(textareaMatches[1])
	lines := strings.Split(recoveryCodesText, "\n")
	recoveryCodeRegex := regexp.MustCompile(
		`^[23456789ABCDEFGHJKLMNPQRSTUVWXYZ]{5}(-[23456789ABCDEFGHJKLMNPQRSTUVWXYZ]{5}){3}$`,
	)
	regeneratedRecoveryCode := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if recoveryCodeRegex.MatchString(trimmed) {
			regeneratedRecoveryCode = trimmed
			break
		}
	}
	if regeneratedRecoveryCode == "" {
		t.Fatal("expected at least one regenerated recovery code")
	}

	form := url.Values{}
	form.Set("Email", email)
	form.Set("BackupCode", regeneratedRecoveryCode)

	signInReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-recovery-sign-in-cmd",
		strings.NewReader(form.Encode()),
	)
	signInReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	signInReq.Header.Set("HX-Request", "true")

	signInRR := httptest.NewRecorder()
	harness.router.ServeHTTP(signInRR, signInReq)

	if signInRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, signInRR.Code)
	}

	if redirect := signInRR.Header().Get("HX-Redirect"); redirect != route.Dashboard() {
		t.Fatalf("expected redirect %q, got %q", route.Dashboard(), redirect)
	}
}

func TestAccountCardsPartialShowsRemainingRecoveryCodesCount(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "recovery-count@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("test-credential-id-recovery-count")).
		SetCredentialJSON([]byte(`{"id":"credential-recovery-count"}`)).
		SetName("Laptop Passkey").
		SaveX(context.Background())

	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
		SetPasskeyRecoveryCodeSalt("test-salt").
		SetPasskeyRecoveryCodeHashes([]string{"a", "b", "c", "d", "e", "f", "g"}).
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	req := httptest.NewRequest(http.MethodPost, "/-/dashboard/account-cards-partial", nil)
	req.AddCookie(sessionCookie)
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	body := rr.Body.String()
	if !strings.Contains(body, "7 backup codes left") {
		t.Fatalf("expected account page to include remaining backup codes count, body was: %s", body)
	}
}

func TestDashboardAccountSystemSplitPages(t *testing.T) {
	harness := newActionTestHarness(t)
	registerDashboardSplitPageRoutes(harness)

	email := "dashboard-split@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)
	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())
	tenantx := createTenantWithPasskeyPolicy(t, harness.mainDB, "Dashboard Split Tenant", false, true)
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, accountx.ID, tenantrole.Owner, true)
	initTenantDB(t, harness, tenantx)

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	dashboardReq := httptest.NewRequest(http.MethodPost, "/-/dashboard/dashboard-cards-partial", nil)
	dashboardReq.AddCookie(sessionCookie)
	dashboardReq.Header.Set("HX-Request", "true")
	dashboardRR := httptest.NewRecorder()
	harness.router.ServeHTTP(dashboardRR, dashboardReq)

	if dashboardRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, dashboardRR.Code)
	}
	if strings.Contains(dashboardRR.Body.String(), "No passkeys registered") {
		t.Fatalf("expected dashboard not to include account passkey cards, body was: %s", dashboardRR.Body.String())
	}
	// the organization has its own page, see DashboardPage
	if strings.Contains(dashboardRR.Body.String(), "Organization «") {
		t.Fatalf("expected dashboard not to repeat the organization's page, body was: %s", dashboardRR.Body.String())
	}

	accountReq := httptest.NewRequest(http.MethodPost, "/-/dashboard/account-cards-partial", nil)
	accountReq.AddCookie(sessionCookie)
	accountReq.Header.Set("HX-Request", "true")
	accountRR := httptest.NewRecorder()
	harness.router.ServeHTTP(accountRR, accountReq)

	if accountRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, accountRR.Code)
	}
	if !strings.Contains(accountRR.Body.String(), "No passkeys registered") {
		t.Fatalf("expected account page to include passkey cards, body was: %s", accountRR.Body.String())
	}

	for _, target := range []string{route.System(), route.SystemSettings()} {
		systemReq := httptest.NewRequest(http.MethodGet, target, nil)
		systemReq.AddCookie(sessionCookie)
		systemRR := httptest.NewRecorder()
		harness.router.ServeHTTP(systemRR, systemReq)

		if systemRR.Code != http.StatusForbidden {
			t.Fatalf("expected status %d for %s, got %d", http.StatusForbidden, target, systemRR.Code)
		}
	}
}

func TestSystemPageAndNavigationRenderForAdmin(t *testing.T) {
	harness := newActionTestHarness(t)
	registerDashboardSplitPageRoutes(harness)

	email := "dashboard-admin@example.com"
	password := "supersecret"
	createAccountWithRole(t, harness.mainDB, email, password, mainrole.Admin)

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	dashboardReq := httptest.NewRequest(http.MethodGet, route.Dashboard(), nil)
	dashboardReq.AddCookie(sessionCookie)
	dashboardRR := httptest.NewRecorder()
	harness.router.ServeHTTP(dashboardRR, dashboardReq)

	// the dashboard of an account in an organization is the organization's page
	organizationPage := dashboardRR.Header().Get("Location")
	if dashboardRR.Code != http.StatusSeeOther || !strings.HasPrefix(organizationPage, "/org/") {
		t.Fatalf("expected a redirect to the organization's page, got %d %q", dashboardRR.Code, organizationPage)
	}

	systemReq := httptest.NewRequest(http.MethodGet, route.SystemSettings(), nil)
	systemReq.AddCookie(sessionCookie)
	systemRR := httptest.NewRecorder()
	harness.router.ServeHTTP(systemRR, systemReq)

	if systemRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, systemRR.Code)
	}
	if !strings.Contains(systemRR.Body.String(), "App status") {
		t.Fatalf("expected system settings page to include app status, body was: %s", systemRR.Body.String())
	}

	statusReq := httptest.NewRequest(http.MethodGet, route.System(), nil)
	statusReq.AddCookie(sessionCookie)
	statusRR := httptest.NewRecorder()
	harness.router.ServeHTTP(statusRR, statusReq)

	if statusRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, statusRR.Code)
	}
	// the section selector's label is the current System page, its dropdown the other sections
	for _, want := range []string{`aria-label="Switch section"`, `class="js-combobox-current`} {
		if !strings.Contains(statusRR.Body.String(), want) {
			t.Fatalf("expected system navigation to render %s, body was: %s", want, statusRR.Body.String())
		}
	}
}

type testTenantsNavigationPlugin struct{}

func (qq *testTenantsNavigationPlugin) Name() string {
	return "test-tenants-navigation"
}

func (qq *testTenantsNavigationPlugin) ExtendMenuItems(
	_ ctxx.Context,
	items []*widget.MenuItem,
) []*widget.MenuItem {
	return append(items, &widget.MenuItem{
		Label:       widget.T("Tenants"),
		LeadingIcon: "apartment",
		HTMXAttrs: widget.HTMXAttrs{
			HxGet: "/tenants/",
		},
	})
}

var _ pluginx.Plugin = (*testTenantsNavigationPlugin)(nil)
var _ pluginx.ExtendMenuItemsHook = (*testTenantsNavigationPlugin)(nil)

func TestPluginMenuItemRendersInSystemNavigationForAdmin(t *testing.T) {
	harness := newActionTestHarness(t)
	registerDashboardSplitPageRoutes(harness)
	plugin := &testTenantsNavigationPlugin{}
	harness.infra.PluginRegistry().SetPlugins(plugin)
	t.Cleanup(func() {
		harness.infra.PluginRegistry().SetPlugins()
	})

	email := "tenants-navigation-admin@example.com"
	password := "supersecret"
	createAccountWithRole(t, harness.mainDB, email, password, mainrole.Admin)

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)
	req := httptest.NewRequest(http.MethodGet, route.SystemSettings(), nil)
	req.AddCookie(sessionCookie)

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Tenants") {
		t.Fatalf("expected system navigation to include tenants, body was: %s", rr.Body.String())
	}
}

func registerDashboardSplitPageRoutes(harness *actionTestHarness) {
	harness.router.RegisterPage(route.DashboardRoute(), harness.actions.Dashboard.DashboardPage.Handler)
	harness.router.RegisterPage(route.AccountRoute(), harness.actions.Dashboard.AccountPage.Handler)
	harness.router.RegisterPage(route.SystemRoute(), harness.actions.Dashboard.SystemStatusPage.Handler)
	harness.router.RegisterPage(
		route.SystemSettingsRoute(),
		harness.actions.Dashboard.SystemSettingsPage.Handler,
	)
	harness.router.RegisterPage(route.SpacesRoute(), harness.actions.Dashboard.OrganizationPage.Handler)
}

func TestPasskeyRecoveryCodesDialogConsumesToken(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "recovery-dialog@example.com"
	password := "supersecret"
	createAccount(t, harness.mainDB, email, password)

	accountx := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(context.Background())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("test-credential-id-dialog")).
		SetCredentialJSON([]byte(`{"id":"credential-dialog"}`)).
		SetName("Tablet Passkey").
		SaveX(context.Background())

	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	req := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/regenerate-passkey-codes-cmd",
		strings.NewReader(confirmedForm(nil).Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie)
	req.Header.Set("HX-Request", "true")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var payload struct {
		RecoveryCodesToken string `json:"recoveryCodesToken"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatalf("expected valid json response: %v", err)
	}
	if payload.RecoveryCodesToken == "" {
		t.Fatal("expected recovery codes token")
	}

	form := url.Values{}
	form.Set("Token", payload.RecoveryCodesToken)

	dialogReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-recovery-codes-dialog",
		strings.NewReader(form.Encode()),
	)
	dialogReq.AddCookie(sessionCookie)
	dialogReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	dialogReq.Header.Set("HX-Request", "true")

	dialogRR := httptest.NewRecorder()
	harness.router.ServeHTTP(dialogRR, dialogReq)

	if dialogRR.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, dialogRR.Code)
	}

	secondDialogReq := httptest.NewRequest(
		http.MethodPost,
		"/-/auth/passkey-recovery-codes-dialog",
		strings.NewReader(form.Encode()),
	)
	secondDialogReq.AddCookie(sessionCookie)
	secondDialogReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	secondDialogReq.Header.Set("HX-Request", "true")

	secondDialogRR := httptest.NewRecorder()
	harness.router.ServeHTTP(secondDialogRR, secondDialogReq)

	if secondDialogRR.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, secondDialogRR.Code)
	}
}

/* commented because Redirect was disabled
func TestCanonicalHostRedirectForAuthRoutes(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "https://app.simpledms.eu")

	harness := newActionTestHarness(t)

	form := url.Values{}
	form.Set("Email", "user@example.com")
	form.Set("Password", "supersecret")

	req := httptest.NewRequest(
		http.MethodPost,
		"http://app.simpledms.ch/-/auth/sign-in-cmd",
		strings.NewReader(form.Encode()),
	)
	req.Host = "app.simpledms.ch"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected status %d, got %d", http.StatusTemporaryRedirect, rr.Code)
	}

	location := rr.Header().Get("Location")
	if location != "https://app.simpledms.eu/-/auth/sign-in-cmd" {
		t.Fatalf("expected location %q, got %q", "https://app.simpledms.eu/-/auth/sign-in-cmd", location)
	}
}
*/

// Backup code and passkey sign-in share the Session helper with password sign-in, so in SaaS
// mode a user whose organizations are all deleted cannot sign in through them either.
func TestPasskeyRecoverySignInCmdRejectsUserWithoutActiveOrganization(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "recovery-orphan@example.com"
	recoveryCode := "ABCD-2345"
	createAccount(t, harness.mainDB, email, "supersecret")
	salt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}
	normalizedCode := strings.ToUpper(strings.ReplaceAll(recoveryCode, "-", ""))
	harness.mainDB.ReadWriteConn.Account.Update().
		Where(account.EmailEQ(entx.NewCIText(email))).
		SetPasskeyLoginEnabled(true).
		SetPasskeyRecoveryCodeSalt(salt).
		SetPasskeyRecoveryCodeHashes([]string{accountutil.PasswordHash(normalizedCode, salt)}).
		ExecX(context.Background())

	form := url.Values{}
	form.Set("Email", email)
	form.Set("BackupCode", recoveryCode)
	req := httptest.NewRequest(
		http.MethodPost, "/-/auth/passkey-recovery-sign-in-cmd", strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rr.Code)
	}
	if len(rr.Result().Cookies()) != 0 {
		t.Fatal("expected no session cookie for an account without an active organization")
	}
	accountx := harness.mainDB.ReadOnlyConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(email))).OnlyX(context.Background())
	if count := harness.mainDB.ReadOnlyConn.Session.Query().
		Where(session.AccountID(accountx.ID)).CountX(context.Background()); count != 0 {
		t.Fatalf("expected no session rows, got %d", count)
	}
}

// Only a hash of the Session cookie is stored, so a copy of the database cannot be used to
// take over Sessions.
func TestSignInStoresOnlyHashedSessionToken(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "hashed-session@example.com"
	password := "supersecret"
	createAccountWithRole(t, harness.mainDB, email, password, mainrole.Admin)
	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)

	accountx := harness.mainDB.ReadOnlyConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(email))).OnlyX(context.Background())
	sessionx := harness.mainDB.ReadOnlyConn.Session.Query().
		Where(session.AccountID(accountx.ID)).OnlyX(context.Background())
	if sessionx.Value == sessionCookie.Value {
		t.Fatal("session cookie value is stored in plaintext")
	}
	if sessionx.Value != sessionmodel.HashValue(sessionCookie.Value) {
		t.Fatal("stored session value is not the hash of the cookie value")
	}

	// Any signed-in-only endpoint works; the harness registers actions, not pages.
	req := httptest.NewRequest(http.MethodPost, "/-/auth/sign-out-cmd", nil)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: sessionx.Value})
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/" {
		t.Fatalf(
			"expected a stored session value to be rejected with a redirect to sign in, got %d %q",
			rr.Code, rr.Header().Get("Location"),
		)
	}
}

func TestSignInRechecksPasswordAfterPreparation(t *testing.T) {
	harness := newActionTestHarness(t)
	const email = "password-changed@example.com"
	createAccount(t, harness.mainDB, email, "previous-password")
	cmd := harness.actions.Auth.SignInCmd
	req := httptest.NewRequest(http.MethodPost, cmd.Endpoint(), strings.NewReader(url.Values{"Email": {email}, "Password": {"previous-password"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rw := httpx.NewResponseWriter(httptest.NewRecorder())
	read, err := harness.mainDB.Tx(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	write, err := cmd.PrepareWrite(rw, httpx.NewRequest(req), harness.router.newVisitorContext(req, read))
	if closeErr := read.Rollback(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	actor := harness.mainDB.ReadWriteConn.Account.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(t.Context())
	setAccountPasswordForTest(t, harness, actor.ID, "replacement-password")
	tx, err := harness.mainDB.Tx(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer rollbackResponseTransaction(tx)
	if err := write(rw, httpx.NewRequest(req), harness.router.newVisitorContext(req, tx)); err != nil {
		t.Fatal(err)
	}
	if tx.Session.Query().Where(session.AccountID(actor.ID)).ExistX(t.Context()) || rw.Header().Get("HX-Redirect") != "" {
		t.Fatal("sign-in accepted the previous password")
	}
}
