package tenantdatamigration

import (
	"context"

	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/sqlx"
)

type Migration interface {
	Key() string
	RunBatch(context.Context, *sqlx.TenantDB, *enttenant.TenantDataMigration) (*BatchResult, error)
}
