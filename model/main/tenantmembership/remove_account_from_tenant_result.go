package tenantmembership

type RemoveAccountFromTenantResult struct {
	IsOwningTenantAssignment bool
	AccountSoftDeleted       bool
}
