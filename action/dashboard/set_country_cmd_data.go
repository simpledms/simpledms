package dashboard

import "github.com/simpledms/simpledms/model/main/common/country"

type SetCountryCmdData struct {
	Country country.Country `validate:"required"`
}
