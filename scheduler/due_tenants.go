package scheduler

import (
	"time"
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
