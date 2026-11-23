package tagging

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	taggingmodel "github.com/simpledms/simpledms/model/tenant/tagging"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type DeleteTagCmdData struct {
	TagID int64
	// FileID int64 // optional
}

type DeleteTagCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewDeleteTagCmd(infra *common.Infra, actions *Actions) *DeleteTagCmd {
	config := actionx.NewConfig(
		actions.Route("delete-tag-cmd"),
		false,
	)
	return &DeleteTagCmd{
		infra, actions, config,
	}
}

// TODO makes no sense in this order because fileID is optional, but more
//
//	consistent
func (qq *DeleteTagCmd) Data(tagID int64) *DeleteTagCmdData {
	return &DeleteTagCmdData{
		TagID: tagID,
		// FileID: fileID,
	}
}

func (qq *DeleteTagCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[DeleteTagCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	// TODO use soft delete instead? must solve unique index then, maybe add a uuid?
	//		would make sense to keep tagAssignments in this case

	// TODO cleanup from time to time all tags that get deleted and files no longer exist
	//		or just after a long time

	tagName, err := taggingmodel.NewTagService().Delete(ctx, data.TagID)
	if err != nil {
		return err
	}

	// not necessarily, can be tested, but is not worth it
	rw.Header().Set("HX-Trigger", event.TagDeleted.String())
	rw.Header().Set("HX-Reswap", "none")
	rw.AddRenderables(wx.NewSnackbarf("«%s» deleted.", tagName))

	return nil
}
