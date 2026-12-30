package timezone_test

import (
	"testing"
	"time"

	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/timezone"
)

func TestAllSelectableAndDefaultTimeZonesAreAvailable(t *testing.T) {
	for _, name := range timezone.Names() {
		if !timezone.IsValid(name) {
			t.Errorf("cannot select %q", name)
		}
		if _, err := time.LoadLocation(name); err != nil {
			t.Error(err)
		}
	}
	for _, name := range country.Unknown.Values() {
		c, err := country.CountryString(name)
		if err != nil {
			t.Fatal(err)
		}
		zone := c.DefaultTimeZone()
		if !timezone.IsValid(zone) || (zone == "UTC" && c != country.Unknown && c != country.Other) {
			t.Errorf("default time zone for %s = %q", c, zone)
		}
	}
}

func TestOrganizationTimeZoneDefaultsToItsCountryUntilChanged(t *testing.T) {
	for _, tc := range []struct {
		country  country.Country
		selected string
		want     string
	}{
		{country.Spain, "", "Europe/Madrid"},
		{country.Spain, "Atlantic/Canary", "Atlantic/Canary"},
		{country.Switzerland, "Local", "Europe/Zurich"},
		{country.Unknown, "", "UTC"},
		{country.Other, "", "UTC"},
	} {
		got := timezone.Resolve(tc.selected, tc.country.DefaultTimeZone()).String()
		if got != tc.want {
			t.Errorf("%s with selection %q: got %s, want %s", tc.country, tc.selected, got, tc.want)
		}
	}
}
