package architecture

import (
	"bytes"
	"fmt"
	"go/version"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var goDirectivePattern = regexp.MustCompile(`(?m)^go\s+(\S+)\s*$`)

var golangImagePattern = regexp.MustCompile(`(?m)^FROM\s+(?:\S+/)?golang:(\d[^\s-]*)`)

var golangciGoPattern = regexp.MustCompile(`(?m)^\s+go:\s*["']?(\d[^"'\s]*)`)

var setupGoPattern = regexp.MustCompile(`(?m)^\s*go-version(?:-input)?:\s*["']?(\d[^"'\s]*)`)

// GoVersionCheck verifies that the files naming a Go version agree with the go directive of
// the module's go.mod, so that images, CI and the linter use the Go that developers build with.
// Other go.mod and go.work files must declare the same directive. Dockerfiles name it in the
// golang image tag, .golangci.yml in run.go, and other files, such as GitHub workflows, in
// go-version or go-version-input. These may name only the language version, 1.27 for 1.27.4.
type GoVersionCheck struct {
	// Files are glob patterns relative to the module root, such as ".github/workflows/*.yml".
	// Each pattern must match a file that names a Go version.
	Files []string
}

const goVersionRule = "every file names the Go version of go.mod"

// Check returns the declarations that name another version, and the patterns that match no
// declaration.
func (qq GoVersionCheck) Check(codebase *Codebase) ([]Violation, error) {
	goModPath := filepath.Join(codebase.rootDir, "go.mod")
	goMod, err := os.ReadFile(goModPath)
	if err != nil {
		return nil, err
	}
	directive := goDirectivePattern.FindSubmatch(goMod)
	if directive == nil {
		return nil, fmt.Errorf("no go directive in %s", goModPath)
	}
	want := string(directive[1])

	var violations []Violation
	for _, pattern := range qq.Files {
		glob := filepath.Join(codebase.rootDir, filepath.FromSlash(pattern))
		filePaths, err := filepath.Glob(glob)
		if err != nil {
			return nil, err
		}
		isDeclared := false
		for _, filePath := range filePaths {
			fileViolations, hasDeclarations, err := qq.checkFile(codebase.rootDir, filePath, want)
			if err != nil {
				return nil, err
			}
			violations = append(violations, fileViolations...)
			isDeclared = isDeclared || hasDeclarations
		}
		if !isDeclared {
			violation := NewViolation(goVersionRule, pattern, "names no Go version")
			violations = append(violations, violation)
		}
	}
	return violations, nil
}

func (qq GoVersionCheck) checkFile(
	rootDir string,
	filePath string,
	want string,
) ([]Violation, bool, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, false, err
	}
	relativePath, err := filepath.Rel(rootDir, filePath)
	if err != nil {
		return nil, false, err
	}
	relativePath = filepath.ToSlash(relativePath)

	pattern, isExact := qq.declarationPattern(relativePath)
	accepted := []string{want}
	if !isExact {
		accepted = append(accepted, strings.TrimPrefix(version.Lang("go"+want), "go"))
	}
	matches := pattern.FindAllSubmatchIndex(content, -1)
	var violations []Violation
	for _, match := range matches {
		declared := string(content[match[2]:match[3]])
		if slices.Contains(accepted, declared) {
			continue
		}
		line := bytes.Count(content[:match[2]], []byte("\n")) + 1
		violations = append(violations, NewViolation(
			goVersionRule,
			fmt.Sprintf("%s:%d", relativePath, line),
			"names Go "+declared+", go.mod declares "+want,
		))
	}
	return violations, len(matches) > 0, nil
}

// declarationPattern returns the pattern that finds the versions a file names, and whether
// they must name the patch version too.
func (qq GoVersionCheck) declarationPattern(relativePath string) (*regexp.Regexp, bool) {
	name := path.Base(relativePath)
	switch {
	case name == "go.mod" || name == "go.work":
		return goDirectivePattern, true
	case strings.HasPrefix(name, "Dockerfile"):
		return golangImagePattern, false
	case strings.HasPrefix(name, ".golangci."):
		return golangciGoPattern, false
	default:
		return setupGoPattern, false
	}
}
