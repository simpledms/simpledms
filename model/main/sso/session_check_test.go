package sso

import "testing"

func TestLocalPathNeverLeavesTheSite(t *testing.T) {
	for target, want := range map[string]string{
		"/org/abc/spaces/?q=a%20b": "/org/abc/spaces/?q=a%20b",
		"/":                        "/",
		"":                         "",
		"dashboard":                "",
		"https://evil.example/":    "",
		"//evil.example/":          "",
		"////evil.example/":        "",
		"/\\evil.example/":         "/%5Cevil.example/",
		"/\tevil":                  "",
		"javascript:alert(1)":      "",
	} {
		if got := LocalPath(target); got != want {
			t.Errorf("LocalPath(%q) = %q, want %q", target, got, want)
		}
	}
}
