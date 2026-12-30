package timezone_test

import (
	"testing"
	"time"

	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/timezone"
)

func TestBrowserTimeZoneAliasesMapToSelectableNames(t *testing.T) {
	for browser, want := range map[string]string{
		"Asia/Calcutta": "Asia/Kolkata",
		"Asia/Katmandu": "Asia/Kathmandu",
		"Europe/Kiev":   "Europe/Kyiv",
		"Etc/UTC":       "UTC",
		"Local":         "Europe/Zurich",
	} {
		got := timezone.Resolve(browser, country.Switzerland.DefaultTimeZone()).String()
		if got != want || !timezone.IsValid(got) {
			t.Errorf("%q resolved to %q, want %q", browser, got, want)
		}
	}
}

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
	if got := timezone.Resolve("Local", country.Other.DefaultTimeZone()); got != time.UTC {
		t.Errorf("invalid browser zone with no known country: %v", got)
	}
}
