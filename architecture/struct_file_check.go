package architecture

import (
	"go/ast"
	"go/token"
	"strings"
	"unicode"
)

// StructFileCheck verifies the file layout of structs: a hand-written file declares at most one
// top-level struct, the file is named after it in snake_case, and the methods of a struct are
// declared in its file. File names are compared without underscores and case, so acronyms may
// be split either way, as in webdav_file_info.go for webDAVFileInfo.
type StructFileCheck struct {
	// Packages are the patterns of the packages to check.
	Packages []string
	// Exceptions are structs tolerated outside a file of their own. An exception that no
	// longer applies is a violation, so the list can only shrink.
	Exceptions []StructException
}

const structFileRule = "each struct has a file of its own with its methods"

// Check returns the structs that are not declared in a file of their own and the methods that
// are declared outside the file of their struct.
func (qq StructFileCheck) Check(codebase *Codebase) []Violation {
	var violations []Violation
	isExceptionUsed := make([]bool, len(qq.Exceptions))
	for _, pkg := range codebase.PackagesMatching(qq.Packages, nil) {
		structFiles := make(map[string]*File)
		for _, file := range pkg.SourceFiles() {
			structs := qq.structs(file)
			for _, spec := range structs {
				structFiles[spec.Name.Name] = file
				if qq.isNamedAfter(file, spec.Name.Name) {
					continue
				}
				qualifiedName := codebase.relative(pkg.ImportPath) + "." + spec.Name.Name
				if index := qq.exceptionIndex(qualifiedName); index >= 0 {
					isExceptionUsed[index] = true
					continue
				}
				violations = append(violations, NewViolation(
					structFileRule,
					codebase.position(file, spec.Name.Pos()),
					qq.structProblem(spec.Name.Name, len(structs)),
				))
			}
		}
		for _, file := range pkg.SourceFiles() {
			violations = append(violations, qq.misplacedMethods(codebase, file, structFiles)...)
		}
	}

	for index, exception := range qq.Exceptions {
		if isExceptionUsed[index] {
			continue
		}
		violations = append(violations, NewViolation(
			structFileRule,
			exception.Struct,
			"is declared in a file of its own; remove the exception",
		))
	}
	return violations
}

// structs returns the top-level named struct types of file.
func (qq StructFileCheck) structs(file *File) []*ast.TypeSpec {
	var structs []*ast.TypeSpec
	for _, decl := range file.Syntax.Decls {
		genDecl, isGenDecl := decl.(*ast.GenDecl)
		if !isGenDecl || genDecl.Tok != token.TYPE {
			continue
		}
		for _, spec := range genDecl.Specs {
			typeSpec := spec.(*ast.TypeSpec)
			_, isStruct := typeSpec.Type.(*ast.StructType)
			if isStruct && !typeSpec.Assign.IsValid() {
				structs = append(structs, typeSpec)
			}
		}
	}
	return structs
}

func (qq StructFileCheck) structProblem(name string, structCount int) string {
	if structCount > 1 {
		return "declares more than one struct; move " + name + " to " + qq.fileName(name)
	}
	return name + " must be declared in a file named after it; rename the file to " +
		qq.fileName(name)
}

func (qq StructFileCheck) misplacedMethods(
	codebase *Codebase,
	file *File,
	structFiles map[string]*File,
) []Violation {
	var violations []Violation
	for _, decl := range file.Syntax.Decls {
		funcDecl, isFuncDecl := decl.(*ast.FuncDecl)
		if !isFuncDecl || funcDecl.Recv == nil || len(funcDecl.Recv.List) == 0 {
			continue
		}
		receiver := qq.receiverName(funcDecl.Recv.List[0].Type)
		structFile, isStruct := structFiles[receiver]
		if !isStruct || structFile == file {
			continue
		}
		violations = append(violations, NewViolation(
			structFileRule,
			codebase.position(file, funcDecl.Name.Pos()),
			"method "+receiver+"."+funcDecl.Name.Name+" belongs in "+structFile.Path,
		))
	}
	return violations
}

// receiverName returns the type name of a receiver such as *List[T].
func (qq StructFileCheck) receiverName(receiver ast.Expr) string {
	for {
		switch expr := receiver.(type) {
		case *ast.Ident:
			return expr.Name
		case *ast.StarExpr:
			receiver = expr.X
		case *ast.ParenExpr:
			receiver = expr.X
		case *ast.IndexExpr:
			receiver = expr.X
		case *ast.IndexListExpr:
			receiver = expr.X
		default:
			return ""
		}
	}
}

func (qq StructFileCheck) isNamedAfter(file *File, name string) bool {
	return strings.ReplaceAll(file.BaseName(), "_", "") == strings.ToLower(name)
}

// fileName suggests a file name for a struct and keeps acronyms together: HTTPServer becomes
// http_server.go.
func (qq StructFileCheck) fileName(name string) string {
	runes := []rune(name)
	var builder strings.Builder
	for index, current := range runes {
		if index > 0 && unicode.IsUpper(current) {
			previous := runes[index-1]
			isNextLower := index+1 < len(runes) && unicode.IsLower(runes[index+1])
			if unicode.IsLower(previous) || unicode.IsDigit(previous) ||
				(unicode.IsUpper(previous) && isNextLower) {
				builder.WriteRune('_')
			}
		}
		builder.WriteRune(unicode.ToLower(current))
	}
	return builder.String() + ".go"
}

func (qq StructFileCheck) exceptionIndex(qualifiedName string) int {
	for index, exception := range qq.Exceptions {
		if exception.Struct == qualifiedName {
			return index
		}
	}
	return -1
}
