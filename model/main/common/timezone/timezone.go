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

// Resolve uses the country default for organizations and backups without a valid time zone.
func Resolve(name, countryDefault string) *time.Location {
	if !IsValid(name) {
		name = countryDefault
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return location
}
