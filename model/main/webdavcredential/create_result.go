package webdavcredential

type CreateResult struct {
	URL         string
	Username    string
	Secret      string
	Permissions Permissions
}
