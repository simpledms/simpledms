package tenantdbs

import (
	"fmt"
	"log"

	"github.com/puzpuzpuz/xsync/v4"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/sqlx"
)

type TenantDBs struct {
	*xsync.Map[int64, *sqlx.TenantDB]
	// open is injected because this package is imported by ctxx and must not depend on the
	// model package that knows how a tenant DB is opened.
	open func(*entmain.Tenant) (*sqlx.TenantDB, error)
}

// NewTenantDBs returns a registry whose LoadOrOpen opens a missing DB with open. With a nil
// open, the registry only holds DBs registered with Store or StoreOrClose, and LoadOrOpen fails
// for a tenant whose DB is not registered.
func NewTenantDBs(open func(*entmain.Tenant) (*sqlx.TenantDB, error)) *TenantDBs {
	if open == nil {
		open = func(tenantx *entmain.Tenant) (*sqlx.TenantDB, error) {
			return nil, fmt.Errorf("database of tenant %d is not open", tenantx.ID)
		}
	}
	return &TenantDBs{
		Map:  xsync.NewMap[int64, *sqlx.TenantDB](),
		open: open,
	}
}

// LoadOrOpen returns the open DB of a tenant and opens it at most once, even when concurrent
// first requests for the same tenant arrive. A failed open is not stored and can be retried.
func (qq *TenantDBs) LoadOrOpen(tenantx *entmain.Tenant) (*sqlx.TenantDB, error) {
	var openErr error
	tenantDB, _ := qq.LoadOrCompute(tenantx.ID, func() (*sqlx.TenantDB, bool) {
		openedDB, err := qq.open(tenantx)
		if err != nil {
			openErr = err
			return nil, true
		}
		return openedDB, false
	})
	if openErr != nil {
		return nil, openErr
	}
	return tenantDB, nil
}

// StoreOrClose registers a DB opened outside of LoadOrOpen. If another caller registered a DB
// for the tenant in the meantime, the given DB is closed and the registered one is returned,
// so no connection pool is leaked or replaced while in use.
func (qq *TenantDBs) StoreOrClose(tenantID int64, tenantDB *sqlx.TenantDB) *sqlx.TenantDB {
	actual, loaded := qq.LoadOrStore(tenantID, tenantDB)
	if loaded && actual != tenantDB {
		if err := tenantDB.Close(); err != nil {
			log.Println(err)
		}
	}
	return actual
}
