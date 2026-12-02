package tenantaccess

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/predicate"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
)

type TenantAccessService struct {
	now func() time.Time
}

func NewTenantAccessService() *TenantAccessService {
	return &TenantAccessService{
		now: time.Now,
	}
}

func (qq *TenantAccessService) activeTenantAssignmentPredicates(
	now time.Time,
	predicates ...predicate.TenantAccountAssignment,
) []predicate.TenantAccountAssignment {
	activePredicates := []predicate.TenantAccountAssignment{
		tenantaccountassignment.Or(
			tenantaccountassignment.ExpiresAtIsNil(),
			tenantaccountassignment.ExpiresAtGT(now),
		),
		tenantaccountassignment.HasAccountWith(account.DeletedAtIsNil()),
		tenantaccountassignment.HasTenantWith(tenant.DeletedAtIsNil()),
	}

	return append(predicates, activePredicates...)
}

func (qq *TenantAccessService) HasActiveTenantAssignment(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
) (bool, error) {
	now := qq.now()

	return mainTx.TenantAccountAssignment.Query().
		Where(qq.activeTenantAssignmentPredicates(
			now,
			tenantaccountassignment.AccountID(accountID),
		)...).
		Exist(ctx)
}

func (qq *TenantAccessService) HasActiveTenantAssignmentForTenant(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
	tenantID int64,
) (bool, error) {
	now := qq.now()

	return mainTx.TenantAccountAssignment.Query().
		Where(qq.activeTenantAssignmentPredicates(
			now,
			tenantaccountassignment.AccountID(accountID),
			tenantaccountassignment.TenantID(tenantID),
		)...).
		Exist(ctx)
}

func (qq *TenantAccessService) IsActiveTenantOwner(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
	tenantID int64,
) (bool, error) {
	now := qq.now()

	return mainTx.TenantAccountAssignment.Query().
		Where(qq.activeTenantAssignmentPredicates(
			now,
			tenantaccountassignment.AccountID(accountID),
			tenantaccountassignment.TenantID(tenantID),
			tenantaccountassignment.RoleEQ(tenantrole.Owner),
		)...).
		Exist(ctx)
}

// ActiveOwningTenant returns the tenant of the account's active owning assignment. It fails
// with a not-found or not-singular error if there is no such assignment or more than one.
func (qq *TenantAccessService) ActiveOwningTenant(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
) (*entmain.Tenant, error) {
	now := qq.now()

	return mainTx.TenantAccountAssignment.Query().
		Where(qq.activeTenantAssignmentPredicates(
			now,
			tenantaccountassignment.AccountID(accountID),
			tenantaccountassignment.IsOwningTenant(true),
		)...).
		QueryTenant().
		Only(ctx)
}

// DefaultInitializedTenant returns the initialized organization the account enters first: the
// one of its default assignment, otherwise the first by name. It reports false if the account
// has no active assignment to an initialized organization.
func (qq *TenantAccessService) DefaultInitializedTenant(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
) (*entmain.Tenant, bool, error) {
	now := qq.now()

	assignments, err := mainTx.TenantAccountAssignment.Query().
		Where(qq.activeTenantAssignmentPredicates(
			now,
			tenantaccountassignment.AccountID(accountID),
			tenantaccountassignment.HasTenantWith(tenant.InitializedAtNotNil()),
		)...).
		WithTenant().
		All(ctx)
	if err != nil {
		return nil, false, err
	}
	if len(assignments) == 0 {
		return nil, false, nil
	}

	slices.SortFunc(assignments, func(a, b *entmain.TenantAccountAssignment) int {
		if a.IsDefault != b.IsDefault {
			if a.IsDefault {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(a.Edges.Tenant.Name, b.Edges.Tenant.Name), cmp.Compare(a.TenantID, b.TenantID))
	})
	return assignments[0].Edges.Tenant, true, nil
}
