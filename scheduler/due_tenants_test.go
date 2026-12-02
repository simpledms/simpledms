package scheduler

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
)

func TestRangeDueTenantsVisitsAllTenantsDuringFirstPasses(t *testing.T) {
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, &sqlx.TenantDB{})
	tenantDBs.Store(2, &sqlx.TenantDB{})

	for _, test := range []struct {
		name                 string
		firstPassesStartedAt time.Time
	}{
		{name: "leasing not started"},
		{name: "first passes after start", firstPassesStartedAt: time.Now().Add(-time.Minute)},
	} {
		t.Run(test.name, func(t *testing.T) {
			scheduler := &Scheduler{tenantDBs: tenantDBs, firstPassesStartedAt: test.firstPassesStartedAt}
			if got := dueTenantIDs(scheduler); !slices.Equal(got, []int64{1, 2}) {
				t.Fatalf("due tenants = %v, want [1 2]", got)
			}
		})
	}
}

func TestRangeDueTenantsSkipsIdleTenantsWithoutLease(t *testing.T) {
	now := time.Now()
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, newWrittenTestTenantDB(t))
	tenantDBs.Store(2, &sqlx.TenantDB{})
	tenantDBs.Store(3, &sqlx.TenantDB{})
	tenantDBs.Store(4, &sqlx.TenantDB{})
	scheduler := &Scheduler{
		tenantDBs:            tenantDBs,
		firstPassesStartedAt: now.Add(-time.Hour),
		idleTenantLeases: map[int64]time.Time{
			3: now.Add(time.Minute),
			4: now.Add(-time.Second),
		},
	}

	if got := dueTenantIDs(scheduler); !slices.Equal(got, []int64{1, 3}) {
		t.Fatalf("due tenants = %v, want recently written 1 and leased 3", got)
	}
}

func TestIsTenantDueIgnoresWritesBeforeStartAndOldWrites(t *testing.T) {
	tenantDB := newWrittenTestTenantDB(t)
	lastWriteAt := tenantDB.LastWriteAt()

	for _, test := range []struct {
		name                 string
		firstPassesStartedAt time.Time
		now                  time.Time
		want                 bool
	}{
		{
			name:                 "write after start within window",
			firstPassesStartedAt: lastWriteAt.Add(-time.Hour),
			now:                  lastWriteAt.Add(recentWriteWindow - time.Second),
			want:                 true,
		},
		{
			name:                 "write after start outside window",
			firstPassesStartedAt: lastWriteAt.Add(-time.Hour),
			now:                  lastWriteAt.Add(recentWriteWindow),
			want:                 false,
		},
		{
			name:                 "write before start, such as a migration",
			firstPassesStartedAt: lastWriteAt.Add(time.Second),
			now:                  lastWriteAt.Add(idleTenantLease + time.Minute),
			want:                 false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			scheduler := &Scheduler{firstPassesStartedAt: test.firstPassesStartedAt}
			if got := scheduler.isTenantDue(1, tenantDB, test.now); got != test.want {
				t.Fatalf("due = %t, want %t", got, test.want)
			}
		})
	}
}

func TestLeaseNextIdleTenantsLeasesEveryTenantWithinOneCycle(t *testing.T) {
	const tenantCount = 150
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	for tenantID := range int64(tenantCount) {
		tenantDBs.Store(tenantID+1, &sqlx.TenantDB{})
	}
	scheduler := &Scheduler{tenantDBs: tenantDBs}

	leaseCounts := make(map[int64]int)
	maxLeasedAtOnce := 0
	now := time.Now()
	for range int(idleTenantVisitCycle / idleTenantLeaseInterval) {
		scheduler.leaseNextIdleTenants(now)
		leasedAtOnce := 0
		for tenantID, leasedUntil := range scheduler.idleTenantLeases {
			if leasedUntil.Equal(now.Add(idleTenantLease)) {
				leaseCounts[tenantID]++
			}
			if now.Before(leasedUntil) {
				leasedAtOnce++
			}
		}
		maxLeasedAtOnce = max(maxLeasedAtOnce, leasedAtOnce)
		now = now.Add(idleTenantLeaseInterval)
	}

	for tenantID := range int64(tenantCount) {
		if leaseCounts[tenantID+1] == 0 {
			t.Fatalf("tenant %d was not leased within one cycle", tenantID+1)
		}
	}
	// 3 tenants per minute, each leased for 6 minutes
	if maxLeasedAtOnce != 18 {
		t.Fatalf("tenants leased at once = %d, want 18", maxLeasedAtOnce)
	}
}

func TestFrequentPassesSkipIdleTenantsButOrphanScanSeesAllTenants(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	writtenTenantDB := newWrittenTestTenantDB(t)
	idleTenantDB := newTestTenantDB(t)
	writtenFile := createProcessedTemporaryFile(t, ctx, writtenTenantDB, "written.pdf")
	idleFile := createProcessedTemporaryFile(t, ctx, idleTenantDB, "idle.pdf")

	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, writtenTenantDB)
	tenantDBs.Store(2, idleTenantDB)
	scheduler := &Scheduler{
		infra:                newEmptyTestObjectStoreInfra(t),
		mainDB:               newTestMainDB(t),
		tenantDBs:            tenantDBs,
		firstPassesStartedAt: time.Now().Add(-time.Hour),
	}

	scheduler.deleteProcessedTempFiles(ctx)

	if writtenTenantDB.ReadOnlyConn.StoredFile.GetX(ctx, writtenFile.ID).DeletedTemporaryFileAt == nil {
		t.Fatal("temporary file of the recently written tenant was not deleted")
	}
	if idleTenantDB.ReadOnlyConn.StoredFile.GetX(ctx, idleFile.ID).DeletedTemporaryFileAt != nil {
		t.Fatal("temporary file of the idle tenant was deleted although the tenant was not due")
	}

	liveObjects, ok := scheduler.liveTemporaryObjectNames(ctx)
	if !ok {
		t.Fatal("live temporary objects could not be loaded")
	}
	if _, ok := liveObjects["tenant/tmp/idle.pdf"]; !ok {
		t.Fatalf("live temporary objects = %v, want the idle tenant's object", liveObjects)
	}
}

// A pass that finds no work must not use the read-write connection; otherwise every visited
// tenant would stay recent and no idle tenant would ever be skipped.
func TestPassesWithoutWorkDoNotRecordWrites(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newWrittenTestTenantDB(t)
	processedFile := createProcessedTemporaryFile(t, ctx, tenantDB, "processed.pdf")
	tenantDB.ReadWriteConn.StoredFile.UpdateOneID(processedFile.ID).
		SetDeletedTemporaryFileAt(time.Now()).
		SetContentSha256("0000000000000000000000000000000000000000000000000000000000000000").
		ExecX(ctx)
	lastWriteAt := tenantDB.LastWriteAt()

	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)
	scheduler := &Scheduler{
		infra:                  newEmptyTestObjectStoreInfra(t),
		mainDB:                 newTestMainDB(t),
		tenantDBs:              tenantDBs,
		previewDiscoveryCursor: make(map[*sqlx.TenantDB]int64),
	}

	scheduler.copyTempFilesToFinalDest(ctx)
	scheduler.deleteProcessedTempFiles(ctx)
	scheduler.recoverStaleTenantUploads(ctx)
	scheduler.releaseStaleWebDAVAliases(ctx)
	scheduler.applyOCRx(ctx)
	scheduler.applyOCRMarkdownx(ctx)
	scheduler.convertPreviewsOnce(ctx)
	scheduler.backfillContentHashesOnce(ctx, filesystem.ContentHashBackfillConfig{MaxFilesPerRun: 1})

	if !tenantDB.LastWriteAt().Equal(lastWriteAt) {
		t.Fatalf("last write = %v after passes without work, want unchanged %v", tenantDB.LastWriteAt(), lastWriteAt)
	}
}

func dueTenantIDs(scheduler *Scheduler) []int64 {
	var tenantIDs []int64
	scheduler.rangeDueTenants(func(tenantID int64, _ *sqlx.TenantDB) bool {
		tenantIDs = append(tenantIDs, tenantID)
		return true
	})
	slices.Sort(tenantIDs)
	return tenantIDs
}

// newWrittenTestTenantDB opens a file-backed tenant DB as in production; creating its schema
// records a write.
func newWrittenTestTenantDB(t *testing.T) *sqlx.TenantDB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tenant.sqlite")
	tenantDB := sqlx.NewTenantDB(
		fmt.Sprintf("file:%s?%s", path, sqlx.SQLiteQueryParamsReadOnly),
		fmt.Sprintf("file:%s?%s", path, sqlx.SQLiteQueryParamsReadWrite),
	)
	t.Cleanup(func() {
		if err := tenantDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := tenantDB.ReadWriteConn.Schema.Create(context.Background()); err != nil {
		t.Fatal(err)
	}
	return tenantDB
}

// createProcessedTemporaryFile creates a stored file that was copied to its final destination
// long enough ago for its temporary object to be deleted.
func createProcessedTemporaryFile(
	t *testing.T,
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	filename string,
) *enttenant.StoredFile {
	t.Helper()
	now := time.Now()
	return tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename(filename).
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename(filename).
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename(filename).
		SetUploadSucceededAt(now).
		SetCopiedToFinalDestinationAt(now.Add(-6 * time.Minute)).
		SaveX(ctx)
}
