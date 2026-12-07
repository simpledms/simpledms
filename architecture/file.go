package architecture

import (
	"go/ast"
	"path"
	"strings"
)

// File is one parsed non-test Go file.
type File struct {
	// Path is relative to the module root and uses forward slashes.
	Path        string
	Syntax      *ast.File
	IsGenerated bool
}

func NewFile(path string, syntax *ast.File, isGenerated bool) *File {
	return &File{
		Path:        path,
		Syntax:      syntax,
		IsGenerated: isGenerated,
	}
}

// ImportNamesWithSuffix returns the names under which the file imports packages whose path
// ends with suffix. It finds packages of other modules too, such as the privacy packages ent
// generates per database or the core's actionx from a wrapping application.
func (qq *File) ImportNamesWithSuffix(suffix string) map[string]bool {
	names := make(map[string]bool)
	for _, spec := range qq.Syntax.Imports {
		importPath := strings.Trim(spec.Path.Value, "\"")
		if !strings.HasSuffix(importPath, suffix) {
			continue
		}
		name := path.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		names[name] = true
	}
	return names
}

// BaseName returns the file name without directory and extension.
func (qq *File) BaseName() string {
	return strings.TrimSuffix(path.Base(qq.Path), ".go")
}
