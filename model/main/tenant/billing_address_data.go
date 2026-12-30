package tenant

import (
	"net/http"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/namex"
)

type BillingAddressData struct {
	Street                string `validate:"required"`
	HouseNumber           string
	AdditionalAddressInfo string
	PostalCode            string          `validate:"required"`
	City                  string          `validate:"required"`
	Country               country.Country `validate:"required"`
}

func NewBillingAddressData(organization *entmain.Tenant) *BillingAddressData {
	return &BillingAddressData{
		Street:                organization.Street,
		HouseNumber:           organization.HouseNumber,
		AdditionalAddressInfo: organization.AdditionalAddressInfo,
		PostalCode:            organization.PostalCode,
		City:                  organization.City,
		Country:               organization.Country,
	}
}

// ApplyTo keeps billing details and the paid plan in the same update.
func (qq BillingAddressData) ApplyTo(update *entmain.TenantUpdateOne, vatNumber string) error {
	vatNumber = namex.Clean(vatNumber)
	// All selectable countries except Switzerland and Other are in the EU/EEA.
	if qq.Country != country.Switzerland && qq.Country != country.Other && vatNumber == "" {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Enter a VAT number for companies in the EU or EEA.")
	}
	update.SetStreet(namex.Clean(qq.Street)).
		SetHouseNumber(namex.Clean(qq.HouseNumber)).
		SetAdditionalAddressInfo(namex.Clean(qq.AdditionalAddressInfo)).
		SetPostalCode(namex.Clean(qq.PostalCode)).
		SetCity(namex.Clean(qq.City)).
		SetCountry(qq.Country).
		SetVatID(vatNumber)
	return nil
}
