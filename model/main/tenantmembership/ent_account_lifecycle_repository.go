package tenantmembership

import (
	"context"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
)

type EntAccountLifecycleRepository struct{}

func NewEntAccountLifecycleRepository() *EntAccountLifecycleRepository {
	return &EntAccountLifecycleRepository{}
}

func (qq *EntAccountLifecycleRepository) TenantAccountAssignmentsByTenant(
	ctx ctxx.Context,
	tenantID int64,
) ([]*entmain.TenantAccountAssignment, error) {
	return ctx.MainCtx().MainTx.TenantAccountAssignment.Query().
		Where(tenantaccountassignment.TenantID(tenantID)).
		All(ctx)
}

func (qq *EntAccountLifecycleRepository) TenantAccountAssignmentByTenantAndAccount(
	ctx ctxx.Context,
	tenantID int64,
	accountID int64,
) (*entmain.TenantAccountAssignment, error) {
	return ctx.MainCtx().MainTx.TenantAccountAssignment.Query().
		Where(
			tenantaccountassignment.TenantID(tenantID),
			tenantaccountassignment.AccountID(accountID),
		).
		Only(ctx)
}

// ActiveAccountByID takes a plain context because the lookup may run with a privacy bypass.
func (qq *EntAccountLifecycleRepository) ActiveAccountByID(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
) (*entmain.Account, error) {
	return mainTx.Account.Query().
		Where(
			account.ID(accountID),
			account.DeletedAtIsNil(),
		).
		Only(ctx)
}
