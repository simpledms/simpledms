package architecture

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var adrFileNamePattern = regexp.MustCompile(`^\d{4}\.\d{2}-[a-z0-9_]+\.md$`)

var adrDatePattern = regexp.MustCompile(`(?m)^(?:[-*] )?Date: \d{4}-\d{2}-\d{2}\s*$`)

var adrStatusPattern = regexp.MustCompile(`(?m)^(?:[-*] )?Status: (.+?)\s*$`)

var adrReferencePattern = regexp.MustCompile(`\d{4}\.\d{2}-[a-z0-9_]+\.md`)

// ADRCheck verifies that architecture decision records are named and headed consistently:
// a date, and a status of proposed, accepted or superseded. A superseded record names the
// record that replaces it.
type ADRCheck struct {
	// Dir is the directory of the records, relative to the module root.
	Dir string
}

const adrRule = "decision records state date and status"

// Check returns the records that break the conventions.
func (qq ADRCheck) Check(codebase *Codebase) ([]Violation, error) {
	dir := filepath.Join(codebase.rootDir, filepath.FromSlash(qq.Dir))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var violations []Violation
	report := func(name string, message string) {
		violations = append(violations, NewViolation(adrRule, qq.Dir+"/"+name, message))
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		if !adrFileNamePattern.MatchString(name) {
			report(name, "must be named YYYY.MM-snake_case_title.md")
		}
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if !adrDatePattern.Match(content) {
			report(name, "needs a line \"Date: YYYY-MM-DD\"")
		}
		status := adrStatusPattern.FindSubmatch(content)
		if status == nil {
			report(name, "needs a line \"Status: proposed|accepted|superseded\"")
			continue
		}
		if problem := qq.statusProblem(dir, name, string(status[1])); problem != "" {
			report(name, problem)
		}
	}
	return violations, nil
}

func (qq ADRCheck) statusProblem(dir string, name string, status string) string {
	switch {
	case status == "proposed" || status == "accepted":
		return ""
	case strings.HasPrefix(status, "superseded"):
		replacement := adrReferencePattern.FindString(status)
		if replacement == "" || replacement == name {
			return "a superseded record must name the record that replaces it"
		}
		if _, err := os.Stat(filepath.Join(dir, replacement)); err != nil {
			return "is superseded by " + replacement + ", which does not exist"
		}
		return ""
	default:
		return "status must be proposed, accepted or superseded, not \"" + status + "\""
	}
}
