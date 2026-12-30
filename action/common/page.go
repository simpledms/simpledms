package common

import (
	"github.com/simpledms/simpledms/common"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/util/httpx"
)

// TODO correct place?
type Page struct {
	// infra *common.Infra
	// title string // TODO or page title?
}

/*
func NewPage(infra *common.Infra, title string) *Page {
	return &Page{
		infra: infra,
		title: title,
	}
}
*/

func (qq *Page) Render(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	infra *common.Infra,
	title string,
	viewx renderable.Renderable,
) error {
	return infra.Renderer().Render(rw, ctx, partial.NewPage(rw, req, ctx, wx.T(title), viewx))
}
