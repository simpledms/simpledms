// Package timezone provides the IANA time zones available to organizations.
package timezone

import (
	_ "embed"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // Also support installations without system zone files.
)

// IANA zone.tab, third column, sorted with UTC added.
//
//go:embed zones.txt
var zones string

var names = strings.Fields(zones)

// Names lists the options in the organization settings.
func Names() []string {
	return slices.Clone(names)
}

// IsValid excludes machine-specific names such as Local.
func IsValid(name string) bool {
	_, ok := slices.BinarySearch(names, name)
	return ok
}

// Some browsers still return older IANA names through Intl.DateTimeFormat.
// Store the matching zone.tab name so the settings form can preselect it.
var browserAliases = map[string]string{
	"Africa/Asmera":         "Africa/Asmara",
	"America/Buenos_Aires":  "America/Argentina/Buenos_Aires",
	"America/Catamarca":     "America/Argentina/Catamarca",
	"America/Coral_Harbour": "America/Atikokan",
	"America/Cordoba":       "America/Argentina/Cordoba",
	"America/Godthab":       "America/Nuuk",
	"America/Indianapolis":  "America/Indiana/Indianapolis",
	"America/Jujuy":         "America/Argentina/Jujuy",
	"America/Louisville":    "America/Kentucky/Louisville",
	"America/Mendoza":       "America/Argentina/Mendoza",
	"Asia/Calcutta":         "Asia/Kolkata",
	"Asia/Katmandu":         "Asia/Kathmandu",
	"Asia/Rangoon":          "Asia/Yangon",
	"Asia/Saigon":           "Asia/Ho_Chi_Minh",
	"Atlantic/Faeroe":       "Atlantic/Faroe",
	"Etc/UTC":               "UTC",
	"Etc/GMT":               "UTC",
	"Europe/Kiev":           "Europe/Kyiv",
	"Pacific/Enderbury":     "Pacific/Kanton",
	"Pacific/Ponape":        "Pacific/Pohnpei",
	"Pacific/Truk":          "Pacific/Chuuk",
}

// Resolve uses the country default for older organizations and missing browser preferences.
func Resolve(name, countryDefault string) *time.Location {
	if canonical, ok := browserAliases[name]; ok {
		name = canonical
	}
	if !IsValid(name) {
		name = countryDefault
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return location
}
