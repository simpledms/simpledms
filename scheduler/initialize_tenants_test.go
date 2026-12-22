package scheduler

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/privacy"
	"filippo.io/age"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/enttenant/migrate"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/encryptor"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/pathx"
)

// A pass initializes every pending tenant and reports the count, so that the scheduler can
// look for tenants registered during the pass right away instead of pausing first. An idle
// pass reports zero, which is when the scheduler pauses.
func TestInitializePendingTenantsReportsInitializedCountAndLeavesNothingPending(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	now := time.Now()
	createTestTenant(t, mainDB, 1, now)
	createTestTenant(t, mainDB, 2, now)
	mainDB.ReadWriteConn.Tenant.UpdateOneID(2).SetInitializedAt(now).SaveX(ctx)
	createTestTenant(t, mainDB, 3, now)
	scheduler := newTenantInitializationScheduler(t, mainDB)
	metaPath := t.TempDir()
	migrationsTenantFS, err := migrate.NewMigrationsTenantFS()
	if err != nil {
		t.Fatal(err)
	}

	initialized := scheduler.initializePendingTenants(ctx, true, metaPath, migrationsTenantFS)

	if initialized != 2 {
		t.Fatalf("initialized tenants = %d, want 2", initialized)
	}
	pending := mainDB.ReadOnlyConn.Tenant.Query().Where(tenant.InitializedAtIsNil()).CountX(ctx)
	if pending != 0 {
		t.Fatalf("pending tenants after pass = %d, want 0", pending)
	}
	for _, tenantID := range []int64{1, 3} {
		if _, isOpen := scheduler.tenantDBs.Load(tenantID); !isOpen {
			t.Fatalf("tenant %d DB is not registered after initialization", tenantID)
		}
	}

	if initialized := scheduler.initializePendingTenants(ctx, true, metaPath, migrationsTenantFS); initialized != 0 {
		t.Fatalf("initialized tenants in idle pass = %d, want 0", initialized)
	}
}

// Organizations are initialized in the order in which they registered. Otherwise an organization
// would wait as long as newer ones keep registering, and its owner could not use it.
func TestInitializePendingTenantsStartsWithTheLongestWaitingTenant(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	now := time.Now()
	for tenantID := int64(1); tenantID <= 3; tenantID++ {
		createTestTenant(t, mainDB, tenantID, now)
	}
	scheduler := newTenantInitializationScheduler(t, mainDB)
	migrationsTenantFS, err := migrate.NewMigrationsTenantFS()
	if err != nil {
		t.Fatal(err)
	}

	scheduler.initializePendingTenants(ctx, true, t.TempDir(), migrationsTenantFS)

	tenantIDs := mainDB.ReadOnlyConn.Tenant.Query().
		Where(tenant.InitializedAtNotNil()).
		Order(tenant.ByInitializedAt()).
		IDsX(ctx)
	if !slices.Equal(tenantIDs, []int64{1, 2, 3}) {
		t.Fatalf("initialization order = %v, want [1 2 3]", tenantIDs)
	}
}

// An account that already belongs to another organization still becomes a user of the newly
// initialized one, with the role of its assignment to it.
func TestInitializePendingTenantsCreatesUsersOfAccountsInOtherTenants(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	now := time.Now()
	createTestTenant(t, mainDB, 1, now)
	mainDB.ReadWriteConn.Tenant.UpdateOneID(1).SetInitializedAt(now).SaveX(ctx)
	createTestTenant(t, mainDB, 2, now)
	accountx := createTestAccount(t, mainDB)
	for tenantID, role := range map[int64]tenantrole.TenantRole{
		1: tenantrole.Owner,
		2: tenantrole.User,
	} {
		mainDB.ReadWriteConn.TenantAccountAssignment.Create().
			SetTenantID(tenantID).
			SetAccountID(accountx.ID).
			SetRole(role).
			SaveX(ctx)
	}
	scheduler := newTenantInitializationScheduler(t, mainDB)
	migrationsTenantFS, err := migrate.NewMigrationsTenantFS()
	if err != nil {
		t.Fatal(err)
	}

	if initialized := scheduler.initializePendingTenants(
		ctx,
		true,
		t.TempDir(),
		migrationsTenantFS,
	); initialized != 1 {
		t.Fatalf("initialized tenants = %d, want 1", initialized)
	}

	tenantDB, isOpen := scheduler.tenantDBs.Load(2)
	if !isOpen {
		t.Fatal("tenant 2 DB is not registered after initialization")
	}
	userx, err := tenantDB.ReadOnlyConn.User.Query().Where(user.AccountID(accountx.ID)).Only(ctx)
	if err != nil {
		t.Fatalf("account has no user in the new tenant: %v", err)
	}
	if userx.Role != tenantrole.User {
		t.Fatalf("user role = %s, want %s", userx.Role, tenantrole.User)
	}
}

func newTenantInitializationScheduler(t *testing.T, mainDB *sqlx.MainDB) *Scheduler {
	t.Helper()

	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	previousIdentity := encryptor.NilableX25519MainIdentity
	encryptor.NilableX25519MainIdentity = identity
	t.Cleanup(func() { encryptor.NilableX25519MainIdentity = previousIdentity })

	tenantDBs := tenantdbs.NewTenantDBs(nil)
	t.Cleanup(func() {
		tenantDBs.Range(func(_ int64, tenantDB *sqlx.TenantDB) bool {
			if err := tenantDB.Close(); err != nil {
				t.Errorf("close tenant db: %v", err)
			}
			return true
		})
	})

	return &Scheduler{
		mainDB:    mainDB,
		tenantDBs: tenantDBs,
		// The data migrations of an empty tenant never open a file.
		infra: common.NewInfra(nil, t.TempDir(), nil, nil, nil, nil),
	}
}

// A tenant whose migration fails stays pending and its database is not kept open.
func TestInitializePendingTenantsClosesTenantDBAfterMigrationError(t *testing.T) {
	fileDescriptorDir := "/proc/self/fd"
	if _, err := os.Stat(fileDescriptorDir); err != nil {
		t.Skip("open files cannot be listed on this system")
	}
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	createTestTenant(t, mainDB, 1, time.Now())
	tenantx := mainDB.ReadOnlyConn.Tenant.GetX(ctx, 1)
	metaPath := t.TempDir()
	tenantDBDir, err := pathx.TenantDBPath(metaPath, tenantx.PublicID.String())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tenantDBDir, 0o777); err != nil {
		t.Fatal(err)
	}
	tenantDBPath := filepath.Join(tenantDBDir, "tenant.sqlite3")
	db, err := sql.Open("sqlite3", tenantDBPath)
	if err != nil {
		t.Fatal(err)
	}
	// virtual tables cannot be altered, so the development schema migration fails
	if _, err := db.Exec("CREATE VIRTUAL TABLE tags USING fts5(name)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	scheduler := newTenantInitializationScheduler(t, mainDB)

	if initialized := scheduler.initializePendingTenants(ctx, true, metaPath, nil); initialized != 0 {
		t.Fatalf("initialized tenants = %d, want 0", initialized)
	}

	entries, err := os.ReadDir(fileDescriptorDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(fileDescriptorDir, entry.Name()))
		if err == nil && strings.HasPrefix(target, tenantDBPath) {
			t.Fatalf("tenant database is still open: %s", target)
		}
	}
}
