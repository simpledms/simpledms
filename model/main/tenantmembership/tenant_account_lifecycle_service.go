package tenantmembership

import (
	"context"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/privacy"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/tenantaccess"
)

func RemoveAccountFromTenant(
	ctx ctxx.Context,
	tenantID int64,
	accountID int64,
) (*RemoveAccountFromTenantResult, error) {
	return removeAccountFromTenant(ctx, ctx, tenantID, accountID, time.Now())
}

// RemoveAccountsFromDeletedTenant removes every account from a tenant that was just deleted.
// The caller must have checked that the acting account is allowed to delete the tenant.
//
// The Account policy hides the members of a deleted tenant, also from platform admins.
// Only the account lookups and updates therefore run with a privacy bypass; the bypass never
// becomes a request context, see docs/invariants/privacy_bypass_scope.md.
func RemoveAccountsFromDeletedTenant(ctx ctxx.Context, tenantID int64, deletedAt time.Time) error {
	repository := NewEntAccountLifecycleRepository()

	assignments, err := repository.TenantAccountAssignmentsByTenant(ctx, tenantID)
	if err != nil {
		return err
	}

	accountCtx := privacy.DecisionContext(ctx, privacy.Allow)
	for _, assignment := range assignments {
		_, err = removeAccountFromTenant(ctx, accountCtx, tenantID, assignment.AccountID, deletedAt)
		if err != nil {
			return err
		}
	}

	return nil
}

// removeAccountFromTenant uses accountCtx for the account lookups and updates only.
func removeAccountFromTenant(
	ctx ctxx.Context,
	accountCtx context.Context,
	tenantID int64,
	accountID int64, deletedAt time.Time,
) (*RemoveAccountFromTenantResult, error) {
	repository := NewEntAccountLifecycleRepository()

	assignment, err := repository.TenantAccountAssignmentByTenantAndAccount(ctx, tenantID, accountID)
	if err != nil {
		if entmain.IsNotFound(err) {
			return &RemoveAccountFromTenantResult{}, nil
		}

		return nil, err
	}
	membership := NewTenantMembership(assignment)

	if membership.IsOwningTenant() {
		err = softDeleteOwningAccount(ctx, accountCtx, repository, accountID, deletedAt)
		if err != nil {
			return nil, err
		}

		return &RemoveAccountFromTenantResult{
			IsOwningTenantAssignment: true,
			AccountSoftDeleted:       true,
		}, nil
	}

	err = membership.Remove(ctx)
	if err != nil {
		return nil, err
	}

	err = invalidateSessionsIfNoActiveTenantAssignment(
		ctx,
		accountCtx,
		repository,
		accountID,
	)
	if err != nil {
		return nil, err
	}

	return &RemoveAccountFromTenantResult{
		IsOwningTenantAssignment: false,
		AccountSoftDeleted:       false,
	}, nil
}

func softDeleteOwningAccount(
	ctx ctxx.Context,
	accountCtx context.Context,
	repository *EntAccountLifecycleRepository,
	accountID int64, deletedAt time.Time,
) error {
	accountx, err := repository.ActiveAccountByID(accountCtx, ctx.MainCtx().MainTx, accountID)
	if err != nil {
		if entmain.IsNotFound(err) {
			return nil
		}

		return err
	}

	accountm := account2.NewAccount(accountx)
	if err := accountm.UnsafeDelete(accountCtx, ctx.MainCtx().MainTx, ctx.MainCtx().Account.ID, deletedAt); err != nil {
		return err
	}

	err = accountm.RemoveAllTenantAssignments(ctx)
	if err != nil {
		return err
	}

	return nil
}

func invalidateSessionsIfNoActiveTenantAssignment(
	ctx ctxx.Context,
	accountCtx context.Context,
	repository *EntAccountLifecycleRepository,
	accountID int64,
) error {
	accountx, err := repository.ActiveAccountByID(accountCtx, ctx.MainCtx().MainTx, accountID)
	if err != nil {
		if entmain.IsNotFound(err) {
			return nil
		}

		return err
	}
	if accountx.Role != mainrole.User {
		return nil
	}

	hasActiveTenantAssignment, err := tenantaccess.NewTenantAccessService().HasActiveTenantAssignment(
		ctx,
		ctx.MainCtx().MainTx,
		accountID,
	)
	if err != nil {
		return err
	}
	if hasActiveTenantAssignment {
		return nil
	}

	accountm := account2.NewAccount(accountx)
	err = accountm.InvalidateSessions(ctx)

	return err
}
