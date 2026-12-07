package admin

type SetTenantUploadLimitOverrideCmdData struct {
	TenantID         string `form_attr_type:"hidden"`
	UseGlobalDefault bool
	IsUnlimited      bool
	MaxUploadSizeMib int64 `validate:"min=0"`
}
