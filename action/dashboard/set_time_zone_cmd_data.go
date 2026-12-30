package dashboard

type SetTimeZoneCmdData struct {
	TimeZone string `validate:"required"`
}
