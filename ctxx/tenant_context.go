package ctxx

// ctxx instead of ctx and context prevents naming conflicts with var names and on import

import (
	"context"
	"time"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/common/timezone"
)

type TenantContext struct {
	context.Context
	*MainContext
	// MainTx      *entmain.Tx
	// Account     *entmain.Account // modelmain.Account would be better, but leads to circular dependency
	TTx        *enttenant.Tx
	TenantID   string
	Tenant     *entmain.Tenant // see comment on Account
	User       *enttenant.User
	isReadOnly bool
	location   *time.Location
	// to dangerous because of newly introduced tmpStoragePrefix
	// StoragePath     string // TODO belongs to context?
	// S3StoragePrefix string
}

func NewTenantContextWithUser(
	mainContext *MainContext,
	tenantTx *enttenant.Tx,
	tenant *entmain.Tenant,
	userx *enttenant.User,
	isReadOnly bool,
) *TenantContext {
	tenantID := tenant.PublicID.String()

	// TODO add a cache for database entities?
	tenantCtx := &TenantContext{
		MainContext: mainContext,
		TTx:         tenantTx,
		TenantID:    tenantID,
		Tenant:      tenant,
		location:    timezone.Resolve(tenant.TimeZone, tenant.Country.DefaultTimeZone()),
		User:        userx,
		isReadOnly:  isReadOnly,
	}
	tenantCtx.Context = context.WithValue(mainContext.Context, tenantCtxKey, tenantCtx)
	return tenantCtx
}

// Location is shared by all members of the organization.
func (qq *TenantContext) Location() *time.Location {
	return qq.location
}

func (qq *TenantContext) UnsafeTenantDB() (*sqlx.TenantDB, bool) {
	return qq.unsafeTenantDBs.Load(qq.Tenant.ID)
}

func (qq *TenantContext) TenantCtx() *TenantContext {
	return qq
}

func (qq *TenantContext) IsReadOnlyTx() bool {
	return qq.isReadOnly
}

func (qq *TenantContext) SpaceCtx() *SpaceContext {
	panic("context not available")
}

func (qq *TenantContext) IsTenantCtx() bool {
	return true
}

func (qq *TenantContext) IsSpaceCtx() bool {
	return false
}
