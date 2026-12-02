package scheduler

import (
	"context"
	"slices"
	"time"

	"github.com/simpledms/simpledms/db/sqlx"
)

// Background work is polled every few seconds, but nearly all tenants are idle. Polling an idle
// tenant keeps its connections, with their page and statement caches, from ever reaching the
// idle timeout. The frequent passes therefore only visit due tenants, see rangeDueTenants.
const (
	// A tenant whose DB was written within this window is visited on every pass. The window
	// covers the delayed follow-up work of a write, such as deleting a copied temporary file
	// after 5 minutes, retrying a failed copy after 5 minutes, retrying previews or recovering
	// their stale claims after up to 15 minutes, and cleaning up uploads without progress for
	// an hour; it is longer than the hour so that the cleanup does not wait for a lease.
	recentWriteWindow = 70 * time.Minute
	// Each tenant is leased once per cycle, for work that does not follow a recent write, such
	// as OCR retries after 12 hours, the content hash backfill, and the preview discovery of
	// legacy files.
	idleTenantVisitCycle    = time.Hour
	idleTenantLeaseInterval = time.Minute
	// Longer than the 5-minute default interval of the content hash backfill, so that every
	// loop passes a leased tenant at least once. A loop with a longer interval, or with a pass
	// that takes longer than the lease, can miss a leased tenant until a later cycle.
	idleTenantLease = 6 * time.Minute
)

// rangeDueTenants calls fn for each open tenant DB that is due for background work: tenants
// with a recent write and tenants leased by leaseNextIdleTenants. Until Run has started the
// leases and its first passes are done, all tenants are due, because skipping tenants without
// leases would starve them, and work may be pending from before the start.
//
// Passes that must see every tenant, such as the scan for orphaned temporary objects, use
// tenantDBs.Range instead.
func (qq *Scheduler) rangeDueTenants(fn func(tenantID int64, tenantDB *sqlx.TenantDB) bool) {
	now := time.Now()
	qq.tenantDBs.Range(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		if !qq.isTenantDue(tenantID, tenantDB, now) {
			return true
		}
		return fn(tenantID, tenantDB)
	})
}

func (qq *Scheduler) isTenantDue(tenantID int64, tenantDB *sqlx.TenantDB, now time.Time) bool {
	if qq.firstPassesStartedAt.IsZero() || now.Before(qq.firstPassesStartedAt.Add(idleTenantLease)) {
		return true
	}
	// Writes before the start, such as the schema and data migrations of every tenant, are
	// covered by the first passes.
	lastWriteAt := tenantDB.LastWriteAt()
	if lastWriteAt.After(qq.firstPassesStartedAt) && now.Sub(lastWriteAt) < recentWriteWindow {
		return true
	}
	qq.idleTenantLeasesMutex.Lock()
	defer qq.idleTenantLeasesMutex.Unlock()
	return now.Before(qq.idleTenantLeases[tenantID])
}

func (qq *Scheduler) leaseIdleTenants() {
	qq.runPeriodically(idleTenantLeaseInterval, func(ctx context.Context) {
		qq.leaseNextIdleTenants(time.Now())
	})
}

// leaseNextIdleTenants leases the next tenants in ID order, continuing after the last leased
// one, so that every tenant is leased once per idleTenantVisitCycle. Leasing few tenants at a
// time spreads their connections over the cycle instead of opening all of them at once.
func (qq *Scheduler) leaseNextIdleTenants(now time.Time) {
	var tenantIDs []int64
	qq.tenantDBs.Range(func(tenantID int64, _ *sqlx.TenantDB) bool {
		tenantIDs = append(tenantIDs, tenantID)
		return true
	})
	if len(tenantIDs) == 0 {
		return
	}
	slices.Sort(tenantIDs)

	ticksPerCycle := int(idleTenantVisitCycle / idleTenantLeaseInterval)
	count := min((len(tenantIDs)+ticksPerCycle-1)/ticksPerCycle, len(tenantIDs))
	start, found := slices.BinarySearch(tenantIDs, qq.idleTenantCursor)
	if found {
		start++
	}

	qq.idleTenantLeasesMutex.Lock()
	defer qq.idleTenantLeasesMutex.Unlock()
	if qq.idleTenantLeases == nil {
		qq.idleTenantLeases = make(map[int64]time.Time)
	}
	for tenantID, leasedUntil := range qq.idleTenantLeases {
		if !now.Before(leasedUntil) {
			delete(qq.idleTenantLeases, tenantID)
		}
	}
	for i := range count {
		tenantID := tenantIDs[(start+i)%len(tenantIDs)]
		qq.idleTenantLeases[tenantID] = now.Add(idleTenantLease)
		qq.idleTenantCursor = tenantID
	}
}
