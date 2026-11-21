package action

import (
	"github.com/simpledms/simpledms/action/admin"
	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/action/browse"
	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/action/dashboard"
	"github.com/simpledms/simpledms/action/documenttype"
	"github.com/simpledms/simpledms/action/inbox"
	"github.com/simpledms/simpledms/action/managespaceusers"
	"github.com/simpledms/simpledms/action/managetags"
	"github.com/simpledms/simpledms/action/managetenantusers"
	"github.com/simpledms/simpledms/action/openfile"
	"github.com/simpledms/simpledms/action/property"
	"github.com/simpledms/simpledms/action/spaces"
	"github.com/simpledms/simpledms/action/staticpage"
	"github.com/simpledms/simpledms/action/tagging"
	"github.com/simpledms/simpledms/action/trash"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/model/main/systemstatus"
)

// value of actions tag seems not important, just that not empty...
// see Router.RegisterActions:54
// TODO rename to Pages?
type Actions struct {
	Dashboard *dashboard.Actions `actions:"dashboard"`
	Browse    *browse.Actions    `actions:"browse"`
	Tagging   *tagging.Actions   `actions:"tagging"`
	Inbox     *inbox.Actions     `actions:"inbox"`
	Common    *acommon.Actions   `actions:"common"`
	// Find         *findq.Actions        `actions:"find"`
	DocumentType      *documenttype.Actions      `actions:"documentType"`
	Spaces            *spaces.Actions            `actions:"spaces"`
	Auth              *auth.Actions              `actions:"auth"`
	Property          *property.Actions          `actions:"property"`
	OpenFile          *openfile.Actions          `actions:"openFile"`
	Admin             *admin.Actions             `actions:"admin"`
	ManageTags        *managetags.Actions        `actions:"manageTags"`
	ManageTenantUsers *managetenantusers.Actions `actions:"manageTenantUsers"`
	ManageSpaceUsers  *managespaceusers.Actions  `actions:"manageSpaceUsers"`
	StaticPage        *staticpage.Actions        `actions:"staticPage"`
	Trash             *trash.Actions             `actions:"trash"`
}

func NewActions(
	infra *common.Infra,
	tenantDBs *tenantdbs.TenantDBs,
	isDevMode bool,
	systemStatusChecker *systemstatus.SystemStatusChecker,
) *Actions {
	commonActions := acommon.NewActions(infra)
	taggingActions := tagging.NewActions(infra, commonActions)
	browseActions := browse.NewActions(infra, commonActions, taggingActions)
	documentTypeActions := documenttype.NewActions(infra, commonActions)
	spacesActions := spaces.NewActions(infra)
	authActions := auth.NewActions(infra)
	adminActions := admin.NewActions(infra)
	trashActions := trash.NewActions(infra, browseActions)

	return &Actions{
		Dashboard: dashboard.NewActions(
			infra,
			tenantDBs,
			commonActions,
			authActions,
			adminActions,
			spacesActions,
			systemStatusChecker,
		),
		Browse:            browseActions,
		Tagging:           taggingActions,
		Inbox:             inbox.NewActions(infra, commonActions, browseActions),
		Common:            commonActions,
		DocumentType:      documentTypeActions,
		Spaces:            spacesActions,
		Auth:              authActions,
		Property:          property.NewActions(infra),
		OpenFile:          openfile.NewActions(infra, commonActions, tenantDBs, isDevMode),
		Admin:             adminActions,
		ManageTags:        managetags.NewActions(infra, commonActions, taggingActions),
		ManageTenantUsers: managetenantusers.NewActions(infra),
		ManageSpaceUsers:  managespaceusers.NewActions(infra),
		StaticPage:        staticpage.NewActions(infra),
		Trash:             trashActions,
	}
}
