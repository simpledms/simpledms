package scheduler

import (
	"context"
	"log"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	"github.com/simpledms/simpledms/model/tenant/tenantdatamigration"
)

func (qq *Scheduler) runTenantDataMigrationsOnce(
	ctx context.Context,
	runner *tenantdatamigration.Runner,
) {
	qq.tenantDBs.Range(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		tenantx, found := qq.tenantByID(ctx, tenantID)
		if !found {
			return true
		}

		qq.runTenantDataMigrations(ctx, runner, tenantDB, tenantx)
		return true
	})
}

func (qq *Scheduler) runTenantDataMigrations(
	ctx context.Context,
	runner *tenantdatamigration.Runner,
	tenantDB *sqlx.TenantDB,
	tenantx *entmain.Tenant,
) {
	migrations := append(
		tenantdatamigration.NewMetadataPublicIDMigrations(),
		filesystem.NewZIPMIMERedetectionMigration(
			qq.infra.FileSystem(),
			tenantx.X25519IdentityEncrypted.Identity(),
		),
	)
	for _, migration := range migrations {
		completed, err := runner.RunToCompletion(ctx, tenantDB, migration)
		if err != nil {
			log.Printf("tenant %d data migration %q failed: %v", tenantx.ID, migration.Key(), err)
			continue
		}
		if completed {
			log.Printf("tenant %d data migration %q status: complete", tenantx.ID, migration.Key())
		}
	}
}
