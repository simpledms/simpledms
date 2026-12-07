package architecture

import (
	"go/ast"
	"regexp"
)

var requestContextConstructorPattern = regexp.MustCompile(`^New\w*Context\w*$`)

// PrivacyBypassCheck finds privacy bypass contexts that leave their local scope. A context
// returned by privacy.DecisionContext must stay in a variable of its own: it must not be
// assigned to ctx, become the Context of a request context, or be passed to a ctxx
// constructor. See docs/invariants/privacy_bypass_scope.md.
type PrivacyBypassCheck struct {
	// Packages are the patterns of the packages to check.
	Packages []string
	// BackgroundPackages run without a request, such as scheduler jobs and commands. They
	// may run entirely with a bypass and are not checked.
	BackgroundPackages []string
}

const privacyBypassRule = "privacy bypass contexts stay local"

// Check returns the places where a bypass context escapes.
func (qq PrivacyBypassCheck) Check(codebase *Codebase) []Violation {
	var violations []Violation
	for _, pkg := range codebase.PackagesMatching(qq.Packages, qq.BackgroundPackages) {
		for _, file := range pkg.SourceFiles() {
			violations = append(violations, qq.checkFile(codebase, file)...)
		}
	}
	return violations
}

func (qq PrivacyBypassCheck) checkFile(codebase *Codebase, file *File) []Violation {
	privacyNames := file.ImportNamesWithSuffix("/privacy")
	if len(privacyNames) == 0 {
		return nil
	}
	ctxxNames := file.ImportNamesWithSuffix("/ctxx")

	var violations []Violation
	report := func(node ast.Node, message string) {
		violations = append(violations, NewViolation(
			privacyBypassRule,
			codebase.position(file, node.Pos()),
			message,
		))
	}

	for _, decl := range file.Syntax.Decls {
		// names of the local variables that hold a bypass context
		bypassNames := make(map[string]bool)
		isBypass := func(expr ast.Expr) bool {
			if ident, isIdent := expr.(*ast.Ident); isIdent {
				return bypassNames[ident.Name]
			}
			call, isCall := expr.(*ast.CallExpr)
			if !isCall {
				return false
			}
			selector, isSelector := call.Fun.(*ast.SelectorExpr)
			if !isSelector || selector.Sel.Name != "DecisionContext" {
				return false
			}
			receiver, isIdent := selector.X.(*ast.Ident)
			return isIdent && privacyNames[receiver.Name]
		}
		assign := func(target ast.Expr, value ast.Expr) {
			if !isBypass(value) {
				return
			}
			switch target := target.(type) {
			case *ast.Ident:
				if target.Name == "ctx" {
					report(target, "a privacy bypass must not be assigned to ctx; "+
						"keep it in a variable of its own")
					return
				}
				bypassNames[target.Name] = true
			case *ast.SelectorExpr:
				if target.Sel.Name == "Context" {
					report(target, "a privacy bypass must not become the Context of a "+
						"request context")
				}
			}
		}

		ast.Inspect(decl, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.AssignStmt:
				if len(node.Lhs) == len(node.Rhs) {
					for index := range node.Lhs {
						assign(node.Lhs[index], node.Rhs[index])
					}
				}
			case *ast.ValueSpec:
				if len(node.Names) == len(node.Values) {
					for index := range node.Names {
						assign(node.Names[index], node.Values[index])
					}
				}
			case *ast.KeyValueExpr:
				key, isIdent := node.Key.(*ast.Ident)
				if isIdent && key.Name == "Context" && isBypass(node.Value) {
					report(node, "a privacy bypass must not become the Context of a "+
						"request context")
				}
			case *ast.CallExpr:
				selector, isSelector := node.Fun.(*ast.SelectorExpr)
				if !isSelector {
					return true
				}
				receiver, isIdent := selector.X.(*ast.Ident)
				if !isIdent || !ctxxNames[receiver.Name] ||
					!requestContextConstructorPattern.MatchString(selector.Sel.Name) {
					return true
				}
				for _, argument := range node.Args {
					if isBypass(argument) {
						report(argument, "a privacy bypass must not be passed to ctxx."+
							selector.Sel.Name)
					}
				}
			}
			return true
		})
	}
	return violations
}
