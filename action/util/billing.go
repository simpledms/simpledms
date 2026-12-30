package util

import (
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/util/httpx"
)

// ApplyBillingDetails binds the additional fields only for paid plans. The initial
// dialog request and admin switches to Trial carry no billing information.
func ApplyBillingDetails(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	update *entmain.TenantUpdateOne,
) error {
	address, err := FormData[tenantmodel.BillingAddressData](rw, req, ctx)
	if err != nil {
		return err
	}
	return address.ApplyTo(update, req.PostForm.Get("VATNumber"))
}
