package admin

type RemovePassphraseCmdData struct {
	CurrentPassphrase string `validate:"required" form_attr_type:"password" form_attrs:"autofocus" form_supporting_text:"The app then starts without being unlocked."`
}
