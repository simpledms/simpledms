package architecture

// ImportRule restricts which tracked packages a set of packages may import. Tracked packages
// belong to the module or to one of its related modules; other imports are ignored.
type ImportRule struct {
	// Name states the rule.
	Name string
	// Packages are the patterns of the packages the rule applies to.
	Packages []string
	// ExcludedPackages are exempt from the rule.
	ExcludedPackages []string
	// Deny lists the patterns that must not be imported.
	Deny []string
	// AllowOnly, if set, lists the only patterns that may be imported.
	AllowOnly []string
	// Exceptions are tolerated imports. An exception that no longer applies is a violation,
	// so the list can only shrink.
	Exceptions []ImportException
}

// Check returns the forbidden imports and the exceptions that are no longer needed.
func (qq ImportRule) Check(codebase *Codebase) []Violation {
	var violations []Violation
	isExceptionUsed := make([]bool, len(qq.Exceptions))

	for _, pkg := range codebase.PackagesMatching(qq.Packages, qq.ExcludedPackages) {
		for _, imported := range pkg.Imports() {
			if !codebase.isTracked(imported) || !qq.isForbidden(codebase, imported) {
				continue
			}
			if index := qq.exceptionIndex(codebase, pkg.ImportPath, imported); index >= 0 {
				isExceptionUsed[index] = true
				continue
			}
			violations = append(violations, NewViolation(
				qq.Name,
				codebase.relative(pkg.ImportPath),
				"must not import "+codebase.relative(imported),
			))
		}
	}

	for index, exception := range qq.Exceptions {
		if isExceptionUsed[index] {
			continue
		}
		violations = append(violations, NewViolation(
			qq.Name,
			exception.Importer,
			"no longer imports "+exception.Imported+"; remove the exception",
		))
	}
	return violations
}

func (qq ImportRule) isForbidden(codebase *Codebase, imported string) bool {
	if codebase.matchesAny(qq.Deny, imported) {
		return true
	}
	return len(qq.AllowOnly) > 0 && !codebase.matchesAny(qq.AllowOnly, imported)
}

func (qq ImportRule) exceptionIndex(codebase *Codebase, importer string, imported string) int {
	for index, exception := range qq.Exceptions {
		if codebase.matches(exception.Importer, importer) &&
			codebase.matches(exception.Imported, imported) {
			return index
		}
	}
	return -1
}
