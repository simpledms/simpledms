package dashboard

type ToggleTenantPasskeyEnforcementCmdData struct {
	TenantID        string `validate:"required" form_attr_type:"hidden"`
	EnforcePasskeys bool   `form_attr_type:"hidden"`
}
