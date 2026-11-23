package openfile

import (
	"os"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	temporaryfilemodel "github.com/simpledms/simpledms/model/main/temporaryfile"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type Actions struct {
	SelectSpacePage   *SelectSpacePage
	UploadFromURLPage *UploadFromURLPage
	UploadFromURLCmd  *UploadFromURLCmd
	UploadFilesCmd    *UploadFilesCmd
	// SelectSpace  *SelectSpace
}

func NewActions(
	infra *common.Infra,
	tenantDBs *tenantdbs.TenantDBs,
	isDevMode bool,
) *Actions {
	var actions = new(Actions)
	uploadFromURLService := temporaryfilemodel.NewUploadFromURLService(
		infra.FileSystem(),
		isDevMode,
		os.Getenv("SIMPLEDMS_OPENCLOUD_ORIGIN"),
		os.Getenv("SIMPLEDMS_OPENCLOUD_PUBLIC_LINK_PASSWORD"),
	)

	// cachex := NewFileUploadCache()

	*actions = Actions{
		SelectSpacePage:   NewSelectSpacePage(infra, actions, tenantDBs),
		UploadFromURLCmd:  NewUploadFromURLCmd(actions, uploadFromURLService),
		UploadFromURLPage: NewUploadFromURLPage(infra, actions, uploadFromURLService),
		UploadFilesCmd:    NewUploadFilesCmd(infra, actions),
		// SelectSpace:  NewSelectSpace(infra, actions, cachex),
	}

	return actions
}

func (qq *Actions) Route(path string) string {
	return route.OpenFileActionsRoute() + path
}
