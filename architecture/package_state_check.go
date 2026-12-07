package architecture

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// PackageStateCheck finds mutable package-level variables: singletons, registries and
// settings that are shared by everything in the process. State belongs to structs that are
// passed explicitly. Lookup tables, compiled patterns, sentinel errors and embedded files are
// not state.
type PackageStateCheck struct {
	// Packages are the patterns of the packages to check.
	Packages []string
	// Exceptions are tolerated variables. An exception that no longer applies is a
	// violation, so the list can only shrink.
	Exceptions []StateException
}

const packageStateRule = "packages hold no mutable state"

// Check returns the mutable package-level variables that are not tolerated.
func (qq PackageStateCheck) Check(codebase *Codebase) []Violation {
	variables := make(map[string]map[string]*packageVariable)
	packages := codebase.PackagesMatching(qq.Packages, nil)
	for _, pkg := range packages {
		variables[pkg.ImportPath] = qq.declaredVariables(codebase, pkg)
	}
	for _, pkg := range packages {
		for _, file := range pkg.SourceFiles() {
			qq.markReassignments(codebase, file, variables[pkg.ImportPath], variables)
		}
	}

	var violations []Violation
	isExceptionUsed := make([]bool, len(qq.Exceptions))
	for _, pkg := range packages {
		names := make([]string, 0, len(variables[pkg.ImportPath]))
		for name := range variables[pkg.ImportPath] {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			variable := variables[pkg.ImportPath][name]
			if variable.problem == "" {
				continue
			}
			qualifiedName := codebase.relative(pkg.ImportPath) + "." + name
			if index := qq.exceptionIndex(qualifiedName); index >= 0 {
				isExceptionUsed[index] = true
				continue
			}
			violations = append(violations, NewViolation(
				packageStateRule,
				variable.position,
				qualifiedName+" "+variable.problem,
			))
		}
	}
	for index, exception := range qq.Exceptions {
		if isExceptionUsed[index] {
			continue
		}
		violations = append(violations, NewViolation(
			packageStateRule,
			exception.Variable,
			"is no longer mutable package state; remove the exception",
		))
	}
	return violations
}

func (qq PackageStateCheck) exceptionIndex(qualifiedName string) int {
	for index, exception := range qq.Exceptions {
		if exception.Variable == qualifiedName {
			return index
		}
	}
	return -1
}

func (qq PackageStateCheck) declaredVariables(
	codebase *Codebase,
	pkg *Package,
) map[string]*packageVariable {
	variables := make(map[string]*packageVariable)
	for _, file := range pkg.SourceFiles() {
		for _, decl := range file.Syntax.Decls {
			genDecl, isGenDecl := decl.(*ast.GenDecl)
			if !isGenDecl || genDecl.Tok != token.VAR {
				continue
			}
			for _, spec := range genDecl.Specs {
				valueSpec := spec.(*ast.ValueSpec)
				for index, name := range valueSpec.Names {
					if name.Name == "_" {
						continue
					}
					variables[name.Name] = &packageVariable{
						position: codebase.position(file, name.Pos()),
						problem:  qq.declarationProblem(genDecl, valueSpec, index),
					}
				}
			}
		}
	}
	return variables
}

// declarationProblem says why a declaration alone makes a variable mutable state.
func (qq PackageStateCheck) declarationProblem(
	decl *ast.GenDecl,
	spec *ast.ValueSpec,
	index int,
) string {
	if selector, isSelector := spec.Type.(*ast.SelectorExpr); isSelector {
		if pkg, isIdent := selector.X.(*ast.Ident); isIdent {
			if pkg.Name == "sync" || pkg.Name == "atomic" {
				return "holds synchronization state"
			}
		}
	}
	if index >= len(spec.Values) {
		if qq.isEmbedded(decl, spec) {
			return ""
		}
		return "is declared without a value, so it is set later"
	}
	switch value := spec.Values[index].(type) {
	case *ast.UnaryExpr:
		if value.Op == token.AND {
			return "holds a pointer to a shared instance"
		}
	case *ast.CallExpr:
		name := ""
		switch function := value.Fun.(type) {
		case *ast.Ident:
			name = function.Name
		case *ast.SelectorExpr:
			name = function.Sel.Name
		}
		if qq.isSentinelError(value) {
			return ""
		}
		if name == "new" || name == "make" || strings.HasPrefix(name, "New") {
			return "holds a shared instance"
		}
	}
	return ""
}

// isSentinelError reports whether call is errors.New.
func (qq PackageStateCheck) isSentinelError(call *ast.CallExpr) bool {
	selector, isSelector := call.Fun.(*ast.SelectorExpr)
	if !isSelector || selector.Sel.Name != "New" {
		return false
	}
	pkg, isIdent := selector.X.(*ast.Ident)
	return isIdent && pkg.Name == "errors"
}

func (qq PackageStateCheck) isEmbedded(decl *ast.GenDecl, spec *ast.ValueSpec) bool {
	for _, doc := range []*ast.CommentGroup{decl.Doc, spec.Doc} {
		if doc == nil {
			continue
		}
		for _, comment := range doc.List {
			if strings.HasPrefix(comment.Text, "//go:embed") {
				return true
			}
		}
	}
	return false
}

// markReassignments marks the package-level variables that file assigns after their
// declaration, in its own package or through an import.
func (qq PackageStateCheck) markReassignments(
	codebase *Codebase,
	file *File,
	ownVariables map[string]*packageVariable,
	allVariables map[string]map[string]*packageVariable,
) {
	importNames := codebase.importNames(file, "...")
	for _, decl := range file.Syntax.Decls {
		localNames := qq.localNames(decl)
		mark := func(target ast.Expr) {
			base, firstSelector := qq.assignmentBase(target)
			if base == nil || localNames[base.Name] {
				return
			}
			problem := "is reassigned at " + codebase.position(file, target.Pos())
			if variable, found := ownVariables[base.Name]; found {
				variable.problem = problem
				return
			}
			importPath, isImport := importNames[base.Name]
			if !isImport || firstSelector == "" {
				return
			}
			if variable, found := allVariables[importPath][firstSelector]; found {
				variable.problem = problem
			}
		}

		ast.Inspect(decl, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.AssignStmt:
				if node.Tok == token.DEFINE {
					return true
				}
				for _, target := range node.Lhs {
					mark(target)
				}
			case *ast.IncDecStmt:
				mark(node.X)
			}
			return true
		})
	}
}

// localNames returns every name a top-level declaration declares locally: parameters,
// results, receivers and local variables. An assignment to such a name is taken as local
// even where the local variable is not in scope, which errs towards missing a reassignment
// rather than reporting a false one.
func (qq PackageStateCheck) localNames(decl ast.Decl) map[string]bool {
	names := make(map[string]bool)
	addFields := func(fields *ast.FieldList) {
		if fields == nil {
			return
		}
		for _, field := range fields.List {
			for _, name := range field.Names {
				names[name.Name] = true
			}
		}
	}
	addIdent := func(expr ast.Expr) {
		if ident, isIdent := expr.(*ast.Ident); isIdent {
			names[ident.Name] = true
		}
	}

	ast.Inspect(decl, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncDecl:
			addFields(node.Recv)
			addFields(node.Type.Params)
			addFields(node.Type.Results)
		case *ast.FuncLit:
			addFields(node.Type.Params)
			addFields(node.Type.Results)
		case *ast.AssignStmt:
			if node.Tok == token.DEFINE {
				for _, target := range node.Lhs {
					addIdent(target)
				}
			}
		case *ast.RangeStmt:
			if node.Tok == token.DEFINE {
				addIdent(node.Key)
				addIdent(node.Value)
			}
		case *ast.DeclStmt:
			genDecl, isGenDecl := node.Decl.(*ast.GenDecl)
			if !isGenDecl {
				return true
			}
			for _, spec := range genDecl.Specs {
				if valueSpec, isValueSpec := spec.(*ast.ValueSpec); isValueSpec {
					for _, name := range valueSpec.Names {
						names[name.Name] = true
					}
				}
			}
		}
		return true
	})
	return names
}

// assignmentBase returns the identifier an assignment target starts with, and the first
// selector applied to it: for pkg.Variable.Field they are pkg and "Variable".
func (qq PackageStateCheck) assignmentBase(target ast.Expr) (*ast.Ident, string) {
	firstSelector := ""
	for {
		switch expr := target.(type) {
		case *ast.Ident:
			return expr, firstSelector
		case *ast.SelectorExpr:
			firstSelector = expr.Sel.Name
			target = expr.X
		case *ast.IndexExpr:
			target = expr.X
		case *ast.StarExpr:
			target = expr.X
		case *ast.ParenExpr:
			target = expr.X
		default:
			return nil, ""
		}
	}
}
