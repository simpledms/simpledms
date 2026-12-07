package architecture

import (
	"go/ast"
)

// CallRule forbids calling a function of other packages.
type CallRule struct {
	// Name states the rule.
	Name string
	// Packages are the patterns of the calling packages the rule applies to.
	Packages []string
	// Callees are the patterns of the packages whose function must not be called.
	Callees []string
	// Function is the name of the forbidden function.
	Function string
}

// Check returns the forbidden calls.
func (qq CallRule) Check(codebase *Codebase) []Violation {
	var violations []Violation
	for _, pkg := range codebase.PackagesMatching(qq.Packages, nil) {
		for _, file := range pkg.SourceFiles() {
			calleeNames := codebase.importNames(file, qq.Callees...)
			if len(calleeNames) == 0 {
				continue
			}
			ast.Inspect(file.Syntax, func(node ast.Node) bool {
				call, isCall := node.(*ast.CallExpr)
				if !isCall {
					return true
				}
				selector, isSelector := call.Fun.(*ast.SelectorExpr)
				if !isSelector || selector.Sel.Name != qq.Function {
					return true
				}
				receiver, isIdent := selector.X.(*ast.Ident)
				if !isIdent {
					return true
				}
				if callee, found := calleeNames[receiver.Name]; found {
					violations = append(violations, NewViolation(
						qq.Name,
						codebase.position(file, call.Pos()),
						"must not call "+codebase.relative(callee)+"."+qq.Function,
					))
				}
				return true
			})
		}
	}
	return violations
}
