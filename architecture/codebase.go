// Package architecture checks the structure of a Go module against explicit rules. Its tests
// are the fitness functions of this repository. Wrapping applications run the same checks
// against their own module.
package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var modulePathPattern = regexp.MustCompile(`(?m)^module\s+(\S+)`)

var generatedFilePattern = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// Codebase holds the parsed non-test Go files of one module.
type Codebase struct {
	rootDir        string
	modulePath     string
	relatedModules []string
	fileSet        *token.FileSet
	packages       map[string]*Package
}

// NewCodebase parses the module in rootDir. Rules can also refer to the packages of
// relatedModules, for example the module a wrapping application builds on.
func NewCodebase(rootDir string, relatedModules ...string) (*Codebase, error) {
	goMod, err := os.ReadFile(filepath.Join(rootDir, "go.mod"))
	if err != nil {
		return nil, err
	}
	match := modulePathPattern.FindSubmatch(goMod)
	if match == nil {
		return nil, fmt.Errorf("no module path in %s", filepath.Join(rootDir, "go.mod"))
	}

	codebase := &Codebase{
		rootDir:        rootDir,
		modulePath:     string(match[1]),
		relatedModules: relatedModules,
		fileSet:        token.NewFileSet(),
		packages:       make(map[string]*Package),
	}
	if err := codebase.load(); err != nil {
		return nil, err
	}
	return codebase, nil
}

func (qq *Codebase) load() error {
	return filepath.WalkDir(qq.rootDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != qq.rootDir && qq.isSkippedDir(path, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		return qq.loadFile(path)
	})
}

// isSkippedDir follows the go tool: it ignores hidden directories, testdata, and nested
// modules. node_modules can contain Go files of npm packages.
func (qq *Codebase) isSkippedDir(path string, name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
		return true
	}
	if name == "testdata" || name == "node_modules" {
		return true
	}
	_, err := os.Stat(filepath.Join(path, "go.mod"))
	return err == nil
}

func (qq *Codebase) loadFile(path string) error {
	source, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	syntax, err := parser.ParseFile(qq.fileSet, path, source, parser.ParseComments)
	if err != nil {
		return err
	}
	relativePath, err := filepath.Rel(qq.rootDir, path)
	if err != nil {
		return err
	}
	relativePath = filepath.ToSlash(relativePath)

	importPath := qq.modulePath
	if dir := filepath.ToSlash(filepath.Dir(relativePath)); dir != "." {
		importPath += "/" + dir
	}
	pkg, found := qq.packages[importPath]
	if !found {
		pkg = NewPackage(importPath, syntax.Name.Name)
		qq.packages[importPath] = pkg
	}
	// Enumer writes the generated-code header of its *.gen.go files without the trailing period.
	isGenerated := strings.HasSuffix(relativePath, ".gen.go") || generatedFilePattern.Match(source)
	pkg.Files = append(pkg.Files, NewFile(relativePath, syntax, isGenerated))
	return nil
}

// Packages returns the packages of the module, ordered by import path.
func (qq *Codebase) Packages() []*Package {
	packages := make([]*Package, 0, len(qq.packages))
	for _, pkg := range qq.packages {
		packages = append(packages, pkg)
	}
	slices.SortFunc(packages, func(a, b *Package) int {
		return strings.Compare(a.ImportPath, b.ImportPath)
	})
	return packages
}

// Package returns the package a pattern without wildcard names.
func (qq *Codebase) Package(pattern string) (*Package, bool) {
	pkg, found := qq.packages[qq.resolve(pattern)]
	return pkg, found
}

// PackagesMatching returns the packages that match one of patterns and none of excluded.
func (qq *Codebase) PackagesMatching(patterns []string, excluded []string) []*Package {
	var packages []*Package
	for _, pkg := range qq.Packages() {
		if qq.matchesAny(patterns, pkg.ImportPath) && !qq.matchesAny(excluded, pkg.ImportPath) {
			packages = append(packages, pkg)
		}
	}
	return packages
}

// resolve makes a pattern absolute. A pattern is an import path relative to the module, "."
// is the root package, and a "/..." suffix also matches every package below. Patterns of
// related modules are written with their full import path.
func (qq *Codebase) resolve(pattern string) string {
	if pattern == "." {
		return qq.modulePath
	}
	if pattern == "..." {
		return qq.modulePath + "/..."
	}
	for _, module := range qq.modules() {
		if pattern == module || strings.HasPrefix(pattern, module+"/") {
			return pattern
		}
	}
	return qq.modulePath + "/" + pattern
}

func (qq *Codebase) modules() []string {
	return append([]string{qq.modulePath}, qq.relatedModules...)
}

func (qq *Codebase) matches(pattern string, importPath string) bool {
	pattern = qq.resolve(pattern)
	if prefix, isTree := strings.CutSuffix(pattern, "/..."); isTree {
		return importPath == prefix || strings.HasPrefix(importPath, prefix+"/")
	}
	return importPath == pattern
}

func (qq *Codebase) matchesAny(patterns []string, importPath string) bool {
	for _, pattern := range patterns {
		if qq.matches(pattern, importPath) {
			return true
		}
	}
	return false
}

// isTracked reports whether importPath belongs to the module or one of its related modules.
func (qq *Codebase) isTracked(importPath string) bool {
	for _, module := range qq.modules() {
		if importPath == module || strings.HasPrefix(importPath, module+"/") {
			return true
		}
	}
	return false
}

// relative shortens an import path of the module for messages.
func (qq *Codebase) relative(importPath string) string {
	if importPath == qq.modulePath {
		return "."
	}
	return strings.TrimPrefix(importPath, qq.modulePath+"/")
}

// position returns "file:line" of pos, relative to the module root.
func (qq *Codebase) position(file *File, pos token.Pos) string {
	return fmt.Sprintf("%s:%d", file.Path, qq.fileSet.Position(pos).Line)
}

// importNames returns the names under which file imports the packages matching patterns.
func (qq *Codebase) importNames(file *File, patterns ...string) map[string]string {
	names := make(map[string]string)
	for _, spec := range file.Syntax.Imports {
		importPath := strings.Trim(spec.Path.Value, "\"")
		if !qq.matchesAny(patterns, importPath) {
			continue
		}
		name := importPath[strings.LastIndex(importPath, "/")+1:]
		if pkg, found := qq.packages[importPath]; found {
			name = pkg.Name
		}
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		names[name] = importPath
	}
	return names
}
