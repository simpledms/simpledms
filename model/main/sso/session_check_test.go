package sso

import (
	"strings"
	"testing"
)

// The callback checks the path again, so a path it accepted once has to stay valid.
func TestLocalPathAcceptsItsOwnResult(t *testing.T) {
	for _, target := range []string{
		"/org/abc/spaces/?q=a%20b",
		"/org\\abc/",
		"/" + strings.Repeat("ü", 700),
	} {
		path := LocalPath(target)
		if got := LocalPath(path); got != path {
			t.Errorf("LocalPath(%.40q) = %.40q, want it unchanged", path, got)
		}
	}
}

func TestLocalPathNeverLeavesTheSite(t *testing.T) {
	for target, want := range map[string]string{
		"/org/abc/spaces/?q=a%20b": "/org/abc/spaces/?q=a%20b",
		"/":                        "/",
		"":                         "",
		"dashboard":                "",
		"https://evil.example/":    "",
		"//evil.example/":          "",
		"////evil.example/":        "",
		"/%2Fevil.example/":        "",
		"/\\evil.example/":         "",
		"/%5Cevil.example/":        "/%5Cevil.example/",
		"/org\\abc/":               "/org%5Cabc/",
		"/\tevil":                  "",
		"javascript:alert(1)":      "",
	} {
		if got := LocalPath(target); got != want {
			t.Errorf("LocalPath(%q) = %q, want %q", target, got, want)
		}
	}
}
