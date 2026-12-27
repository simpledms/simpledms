package util

import (
	"github.com/simpledms/simpledms/db/enttenant"
)

// PropertyLabel returns the name of a field followed by its unit, for example "Total (CHF)".
func PropertyLabel(propertyx *enttenant.Property) string {
	if propertyx.Unit == "" {
		return propertyx.Name
	}
	return propertyx.Name + " (" + propertyx.Unit + ")"
}
