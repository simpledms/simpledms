package admin

type SetGlobalUploadLimitCmdData struct {
	IsUnlimited      bool
	MaxUploadSizeMib int64 `validate:"min=0"`
}
