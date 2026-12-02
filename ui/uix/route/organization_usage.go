package route

import "fmt"

func OrganizationUsageRoute() string {
	return "GET /org/{tenant_id}/usage/"
}

func OrganizationUsage(tenantID string) string {
	return fmt.Sprintf("/org/%s/usage/", tenantID)
}
