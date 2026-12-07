package architecture

import (
	"slices"
	"strings"
)

// Package is one Go package of a Codebase.
type Package struct {
	ImportPath string
	Name       string
	Files      []*File
}

func NewPackage(importPath string, name string) *Package {
	return &Package{
		ImportPath: importPath,
		Name:       name,
	}
}

// Imports returns the import paths of all files, including generated ones.
func (qq *Package) Imports() []string {
	var imports []string
	for _, file := range qq.Files {
		for _, spec := range file.Syntax.Imports {
			importPath := strings.Trim(spec.Path.Value, "\"")
			if !slices.Contains(imports, importPath) {
				imports = append(imports, importPath)
			}
		}
	}
	slices.Sort(imports)
	return imports
}

// SourceFiles returns the files that are written by hand.
func (qq *Package) SourceFiles() []*File {
	var files []*File
	for _, file := range qq.Files {
		if !file.IsGenerated {
			files = append(files, file)
		}
	}
	return files
}
