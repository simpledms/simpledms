package util

import (
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

// FormFieldsFunc returns additional fields for the form of a request.
type FormFieldsFunc func(req *httpx.Request, ctx ctxx.Context) ([]widget.IWidget, error)

type FormHelper[T any] struct {
	infra *common.Infra
	*actionx.Config
	formTitle         *widget.Text
	submitButtonLabel *widget.Text
	// hxTarget            string
	isMultipartFormData bool
	nilableDescription  func(data *T) *widget.Text
	nilableExtraFields  FormFieldsFunc
}

func NewFormHelper[T any](
	infra *common.Infra,
	config *actionx.Config,
	formTitle *widget.Text,
	// hxTarget string,
) *FormHelper[T] {
	return &FormHelper[T]{
		infra:             infra,
		Config:            config,
		formTitle:         formTitle,
		submitButtonLabel: widget.T("Save"),
		// hxTarget:  hxTarget,
	}
}

func NewFormHelperX[T any](
	infra *common.Infra,
	config *actionx.Config,
	formTitle *widget.Text,
	submitButtonLabel *widget.Text,
	// hxTarget string,
) *FormHelper[T] {
	if submitButtonLabel == nil {
		submitButtonLabel = widget.T("Save")
	}
	return &FormHelper[T]{
		infra:             infra,
		Config:            config,
		formTitle:         formTitle,
		submitButtonLabel: submitButtonLabel,
		// hxTarget:  hxTarget,
	}
}

func (qq *FormHelper[T]) SetIsMultipartFormData(val bool) {
	qq.isMultipartFormData = val
}

// SetDescription shows a text above the fields, for example what the user confirms with the form.
func (qq *FormHelper[T]) SetDescription(description func(data *T) *widget.Text) *FormHelper[T] {
	qq.nilableDescription = description
	return qq
}

// SetExtraFields appends fields that do not come from T.
func (qq *FormHelper[T]) SetExtraFields(extraFields FormFieldsFunc) *FormHelper[T] {
	qq.nilableExtraFields = extraFields
	return qq
}

// usually you don't want to overwrite this and create a separate form action instead;
// this is mainly a helper for forms that can be rendered from the XData or XFormData struct
func (qq *FormHelper[T]) FormHandler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	// TODO do prep if necessary... (filter selects, etc.)
	// TODO set default value, for example for current

	data, err := FormDataX[T](rw, req, ctx, true)
	if err != nil {
		return err
	}

	var extraFields []widget.IWidget
	if qq.nilableExtraFields != nil {
		extraFields, err = qq.nilableExtraFields(req, ctx)
		if err != nil {
			return err
		}
	}

	wrapper := req.URL.Query().Get("wrapper")
	hxTarget := req.URL.Query().Get("hx-target")

	qq.infra.Renderer().RenderX(rw, ctx,
		qq.Form(
			ctx,
			data,
			actionx.ResponseWrapper(wrapper),
			qq.submitButtonLabel,
			hxTarget,
			extraFields...,
		),
	)
	return nil
}

// TODO is this the correct location? it's app specific?
// TODO rename to PopoverLink or FullscreenLink?
// TODO probably deprecated? ModalLinkAttrs would be better choice
func (qq *FormHelper[T]) ModalLink(data *T, child widget.IWidget, hxTargetForm string) *widget.Link {
	return &widget.Link{
		HTMXAttrs: qq.ModalLinkAttrs(data, hxTargetForm),
		Child:     child,
	}
}

// The target parameter is retained for form-link compatibility; commands notify islands.
func (qq *FormHelper[T]) ModalLinkAttrs(data *T, hxTargetForm string) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost: qq.FormEndpointWithParams(actionx.ResponseWrapperDialog, hxTargetForm),
		HxVals: util.JSON(data),
		// LoadInDialog: true,
		LoadInPopover: true,
	}
}

// TODO make formTitle customizable, as param?
func (qq *FormHelper[T]) Form(
	ctx ctxx.Context,
	formData *T,
	wrapper actionx.ResponseWrapper,
	submitButtonLabel *widget.Text,
	hxTarget string,
	extraFields ...widget.IWidget,
) renderable.Renderable {
	var formSubmitBtn *widget.Text
	if wrapper == actionx.ResponseWrapperNone {
		formSubmitBtn = submitButtonLabel
	}

	var children []widget.IWidget
	if qq.nilableDescription != nil {
		children = append(children, qq.nilableDescription(formData).SetWrap())
	}
	children = append(children, widget.NewFormFields(ctx, formData))
	children = append(children, extraFields...)

	form := &widget.Form{
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.Endpoint(),
			HxSwap: "none",
		},
		SubmitLabel:         formSubmitBtn,
		IsMultipartFormData: qq.isMultipartFormData,
		Children:            children,
	}

	return WrapWidget(qq.formTitle, submitButtonLabel, form, wrapper, widget.DialogLayoutDefault)
}

// MapFormData and not just FormData or Data to prevent naming conflicts and mix-ups with default
// Data method (simulated data constructor)
// TODO why is this necessary? seems like just an alias
func (qq *FormHelper[T]) MapFormData(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) (*T, error) {
	return FormData[T](rw, req, ctx)
}
