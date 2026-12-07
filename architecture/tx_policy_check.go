package architecture

import (
	"go/ast"
	"slices"
	"strings"
)

// TxPolicyCheck verifies the transaction policy of browser actions. Pages, partials, dialogs,
// forms and widgets are queries and pass a read-only policy to actionx.NewConfig; commands
// run in write transactions. The file name suffix of a handler says which one it is.
type TxPolicyCheck struct {
	// Packages are the patterns of the action packages.
	Packages []string
	// ReadOnlyCommands are the files of commands that only change view state, such as
	// filters, and therefore run read-only despite their name. A file that no longer does
	// is a violation, so the list can only shrink.
	ReadOnlyCommands []string
}

const txPolicyRule = "queries are read-only and commands write"

// Check returns the handlers whose transaction policy contradicts their kind.
func (qq TxPolicyCheck) Check(codebase *Codebase) []Violation {
	var violations []Violation
	var readOnlyCommands []string
	for _, pkg := range codebase.PackagesMatching(qq.Packages, nil) {
		for _, file := range pkg.SourceFiles() {
			for _, call := range qq.newConfigCalls(file) {
				problem, isReadOnlyCommand := qq.problem(file, call)
				if isReadOnlyCommand {
					readOnlyCommands = append(readOnlyCommands, file.Path)
				}
				if problem != "" {
					violations = append(violations, NewViolation(
						txPolicyRule,
						codebase.position(file, call.Pos()),
						problem,
					))
				}
			}
		}
	}
	for _, path := range qq.ReadOnlyCommands {
		if !slices.Contains(readOnlyCommands, path) {
			violations = append(violations, NewViolation(
				txPolicyRule,
				path,
				"is not a read-only command anymore; remove it from the list",
			))
		}
	}
	return violations
}

func (qq TxPolicyCheck) newConfigCalls(file *File) []*ast.CallExpr {
	actionxNames := file.ImportNamesWithSuffix("/util/actionx")
	if len(actionxNames) == 0 {
		return nil
	}
	var calls []*ast.CallExpr
	ast.Inspect(file.Syntax, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		selector, isSelector := call.Fun.(*ast.SelectorExpr)
		if !isSelector || selector.Sel.Name != "NewConfig" {
			return true
		}
		receiver, isIdent := selector.X.(*ast.Ident)
		if isIdent && actionxNames[receiver.Name] {
			calls = append(calls, call)
		}
		return true
	})
	return calls
}

// problem returns what is wrong with a NewConfig call, and whether the call declares a
// read-only command.
func (qq TxPolicyCheck) problem(file *File, call *ast.CallExpr) (string, bool) {
	if len(call.Args) != 2 {
		return "actionx.NewConfig takes the endpoint and the read-only flag", false
	}
	flag, isIdent := call.Args[1].(*ast.Ident)
	if !isIdent || (flag.Name != "true" && flag.Name != "false") {
		return "the read-only flag must be the literal true or false", false
	}
	isReadOnly := flag.Name == "true"

	baseName := file.BaseName()
	kind := baseName[strings.LastIndex(baseName, "_")+1:]
	switch kind {
	case "page", "partial", "dialog", "form", "widget":
		if !isReadOnly {
			return "a " + kind + " is a query and must be read-only; move writes to a command",
				false
		}
	case "cmd":
		if isReadOnly && !slices.Contains(qq.ReadOnlyCommands, file.Path) {
			return "a command runs in a write transaction; if it only changes view state, " +
				"list it as a read-only command", true
		}
		return "", isReadOnly
	default:
		return "the file name of a handler must end with _cmd, _page, _partial, _dialog, " +
			"_form or _widget", false
	}
	return "", false
}
