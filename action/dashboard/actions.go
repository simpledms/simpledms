package dashboard

import (
	"strings"

	"github.com/simpledms/simpledms/action/admin"
	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/action/spaces"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/model/main/systemstatus"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type Actions struct {
	AuthActions  *auth.Actions
	AdminActions *admin.Actions
	Spaces       *spaces.Actions

	DashboardPage                     *DashboardPage
	OrganizationPage                  *OrganizationPage
	DashboardCardsPartial             *DashboardCardsPartial
	AccountPage                       *AccountPage
	AccountCardsPartial               *AccountCardsPartial
	WebDAVCredentialsPage             *WebDAVCredentialsPage
	WebDAVCredentialListPartial       *WebDAVCredentialListPartial
	WebDAVCredentialFilterDialog      *WebDAVCredentialFilterDialog
	SystemSettingsPage                *SystemSettingsPage
	SystemCardsPartial                *SystemCardsPartial
	SystemStatusPage                  *SystemStatusPage
	SystemStatusPartial               *SystemStatusPartial
	OrganizationSettingsPage          *OrganizationSettingsPage
	OrganizationUsagePage             *OrganizationUsagePage
	ToggleTenantPasskeyEnforcementCmd *ToggleTenantPasskeyEnforcementCmd
	RenameOrganizationCmd             *RenameOrganizationCmd
	SetCountryCmd                     *SetCountryCmd
	SetTimeZoneCmd                    *SetTimeZoneCmd
	SetPermanentDeletionCmd           *SetPermanentDeletionCmd
	SaveSSOConnectionCmd              *SaveSSOConnectionCmd
	ToggleSSORequirementCmd           *ToggleSSORequirementCmd
	DeleteSSOConnectionCmd            *DeleteSSOConnectionCmd
	SetSSOUserCreationCmd             *SetSSOUserCreationCmd
	ChangeOrganizationPlanDialog      *ChangeOrganizationPlanDialog
	ChangeOrganizationPlanCmd         *ChangeOrganizationPlanCmd
	CreateWebDAVCredentialCmd         *CreateWebDAVCredentialCmd
	EditWebDAVCredentialCmd           *EditWebDAVCredentialCmd
	RevokeWebDAVCredentialCmd         *RevokeWebDAVCredentialCmd
	MCPCredentialsPage                *MCPCredentialsPage
	MCPCredentialListPartial          *MCPCredentialListPartial
	MCPCredentialFilterDialog         *MCPCredentialFilterDialog
	CreateMCPCredentialCmd            *CreateMCPCredentialCmd
	EditMCPCredentialCmd              *EditMCPCredentialCmd
	RevokeMCPCredentialCmd            *RevokeMCPCredentialCmd
}

func NewActions(
	infra *common.Infra,
	tenantDBs *tenantdbs.TenantDBs,
	authActions *auth.Actions,
	adminActions *admin.Actions,
	spacesActions *spaces.Actions,
	systemStatusChecker *systemstatus.SystemStatusChecker,
) *Actions {
	connectionService := sso.NewConnectionService()
	actions := new(Actions)
	*actions = Actions{
		AuthActions:  authActions,
		AdminActions: adminActions,
		Spaces:       spacesActions,

		DashboardPage:                     NewDashboardPage(infra, actions),
		OrganizationPage:                  NewOrganizationPage(infra, actions),
		DashboardCardsPartial:             NewDashboardCardsPartial(infra, actions),
		AccountPage:                       NewAccountPage(infra, actions),
		AccountCardsPartial:               NewAccountCardsPartial(infra, actions),
		WebDAVCredentialsPage:             NewWebDAVCredentialsPage(infra, actions),
		WebDAVCredentialListPartial:       NewWebDAVCredentialListPartial(infra, actions),
		WebDAVCredentialFilterDialog:      NewWebDAVCredentialFilterDialog(infra, actions),
		SystemSettingsPage:                NewSystemSettingsPage(infra, actions),
		SystemCardsPartial:                NewSystemCardsPartial(infra, actions),
		SystemStatusPage:                  NewSystemStatusPage(infra, actions),
		SystemStatusPartial:               NewSystemStatusPartial(infra, actions, systemStatusChecker),
		OrganizationSettingsPage:          NewOrganizationSettingsPage(infra, actions),
		OrganizationUsagePage:             NewOrganizationUsagePage(infra),
		ToggleTenantPasskeyEnforcementCmd: NewToggleTenantPasskeyEnforcementCmd(infra, actions),
		RenameOrganizationCmd:             NewRenameOrganizationCmd(infra, actions),
		SetCountryCmd:                     NewSetCountryCmd(infra, actions),
		SetTimeZoneCmd:                    NewSetTimeZoneCmd(infra, actions),
		SetPermanentDeletionCmd:           NewSetPermanentDeletionCmd(infra, actions),
		SaveSSOConnectionCmd:              NewSaveSSOConnectionCmd(infra, actions, connectionService),
		ToggleSSORequirementCmd:           NewToggleSSORequirementCmd(infra, actions, connectionService),
		DeleteSSOConnectionCmd:            NewDeleteSSOConnectionCmd(infra, actions, connectionService),
		SetSSOUserCreationCmd:             NewSetSSOUserCreationCmd(infra, actions, connectionService),
		ChangeOrganizationPlanDialog:      NewChangeOrganizationPlanDialog(infra, actions),
		ChangeOrganizationPlanCmd:         NewChangeOrganizationPlanCmd(infra, actions),
		CreateWebDAVCredentialCmd:         NewCreateWebDAVCredentialCmd(infra, tenantDBs, actions),
		EditWebDAVCredentialCmd:           NewEditWebDAVCredentialCmd(infra, actions),
		RevokeWebDAVCredentialCmd:         NewRevokeWebDAVCredentialCmd(infra, actions),
		MCPCredentialsPage:                NewMCPCredentialsPage(infra, actions),
		MCPCredentialListPartial:          NewMCPCredentialListPartial(infra, actions),
		MCPCredentialFilterDialog:         NewMCPCredentialFilterDialog(infra, actions),
		CreateMCPCredentialCmd:            NewCreateMCPCredentialCmd(infra, actions),
		EditMCPCredentialCmd:              NewEditMCPCredentialCmd(infra, actions),
		RevokeMCPCredentialCmd:            NewRevokeMCPCredentialCmd(infra, actions),
	}

	return actions
}

func (qq *Actions) Route(path string) string {
	return route.DashboardActionsRoute() + path
}

// tenantRoute puts the organization into the path, so the action resolves it from there
// instead of from a form value.
func (qq *Actions) tenantRoute(path string) string {
	return "/org/{tenant_id}" + qq.Route(path)
}

// tenantEndpoint resolves the organization in an endpoint registered with tenantRoute.
func tenantEndpoint(endpoint string, tenantID string) string {
	return strings.Replace(endpoint, "{tenant_id}", tenantID, 1)
}
