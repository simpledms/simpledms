package architecture_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// newFixture parses a module that consists of files, keyed by their path. The files are
// parsed only, so they may import packages that do not exist.
func newFixture(t *testing.T, files map[string]string) *architecture.Codebase {
	t.Helper()
	dir := t.TempDir()
	if _, found := files["go.mod"]; !found {
		files["go.mod"] = "module example.test/app\n"
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	codebase, err := architecture.NewCodebase(dir)
	if err != nil {
		t.Fatal(err)
	}
	return codebase
}

// requireViolations fails unless every wanted fragment matches exactly one violation and no
// violation is left over.
func requireViolations(t *testing.T, violations []architecture.Violation, want ...string) {
	t.Helper()
	remaining := make([]string, 0, len(violations))
	for _, violation := range violations {
		remaining = append(remaining, violation.String())
	}
	for _, fragment := range want {
		index := -1
		for candidate, violation := range remaining {
			if strings.Contains(violation, fragment) {
				index = candidate
				break
			}
		}
		if index < 0 {
			t.Errorf("no violation contains %q", fragment)
			continue
		}
		remaining = append(remaining[:index], remaining[index+1:]...)
	}
	for _, violation := range remaining {
		t.Errorf("unexpected violation: %s", violation)
	}
}

func TestImportRuleReportsForbiddenImportsAndStaleExceptions(t *testing.T) {
	codebase := newFixture(t, map[string]string{
		"util/text/text.go": `package text

import (
	"strings"

	"example.test/app/model/order"
	"example.test/app/util/other"
)
`,
		"util/other/other.go": "package other\n",
		"model/order/order.go": `package order

import "example.test/app/util/text"
`,
	})
	rule := architecture.ImportRule{
		Name:      "utilities depend only on utilities",
		Packages:  []string{"util/..."},
		AllowOnly: []string{"util/..."},
	}
	requireViolations(t, rule.Check(codebase), "util/text: must not import model/order")

	rule.Exceptions = []architecture.ImportException{
		{Importer: "util/text", Imported: "model/order", Reason: "fixture"},
		{Importer: "util/other", Imported: "model/order", Reason: "fixture"},
	}
	requireViolations(t, rule.Check(codebase), "util/other: no longer imports model/order")

	deny := architecture.ImportRule{
		Name:             "nothing imports utilities",
		Packages:         []string{"..."},
		ExcludedPackages: []string{"util/..."},
		Deny:             []string{"util/..."},
	}
	requireViolations(t, deny.Check(codebase), "model/order: must not import util/text")
}

func TestCallRuleReportsForbiddenCalls(t *testing.T) {
	codebase := newFixture(t, map[string]string{
		"core/action/actions.go": "package action\n",
		"wrapper/wrapper.go": `package wrapper

import coreaction "example.test/app/core/action"

func compose() {
	_ = coreaction.NewActions()
	_ = coreaction.Other()
}
`,
	})
	rule := architecture.CallRule{
		Name:     "wrappers reuse the core action set",
		Packages: []string{"wrapper"},
		Callees:  []string{"core/action/..."},
		Function: "NewActions",
	}
	requireViolations(t, rule.Check(codebase),
		"wrapper/wrapper.go:6: must not call core/action.NewActions")
}

func TestPrivacyBypassCheckReportsContextsThatLeaveTheirScope(t *testing.T) {
	handler := `package handler

import (
	"context"

	"example.test/app/ctxx"
	mainprivacy "example.test/app/db/entmain/privacy"
)

func reassigned(ctx context.Context) {
	ctx = mainprivacy.DecisionContext(ctx, mainprivacy.Allow)
}

func parent(ctx context.Context, mainCtx *ctxx.MainContext) {
	bypass := mainprivacy.DecisionContext(ctx, mainprivacy.Allow)
	mainCtx.Context = bypass
}

func constructed(ctx context.Context) {
	bypass := mainprivacy.DecisionContext(ctx, mainprivacy.Allow)
	_ = ctxx.NewVisitorContext(bypass)
}

func local(ctx context.Context) context.Context {
	bootstrapCtx := mainprivacy.DecisionContext(ctx, mainprivacy.Allow)
	return bootstrapCtx
}
`
	codebase := newFixture(t, map[string]string{
		"handler/handler.go": handler,
		"job/job.go":         strings.Replace(handler, "package handler", "package job", 1),
	})
	check := architecture.PrivacyBypassCheck{
		Packages:           []string{"..."},
		BackgroundPackages: []string{"job"},
	}
	requireViolations(t, check.Check(codebase),
		"handler/handler.go:11: a privacy bypass must not be assigned to ctx",
		"handler/handler.go:16: a privacy bypass must not become the Context",
		"handler/handler.go:21: a privacy bypass must not be passed to ctxx.NewVisitorContext",
	)
}

func TestPackageStateCheckReportsMutablePackageVariables(t *testing.T) {
	codebase := newFixture(t, map[string]string{
		"settings/settings.go": `package settings

import (
	"embed"
	"errors"
	"regexp"
)

var ErrMissing = errors.New("missing")

var pattern = regexp.MustCompile("a")

var table = []string{"a"}

//go:embed files
var files embed.FS

var limit = 1

var Mode = "a"

var registry = NewRegistry()

var current *Registry

func SetLimit(value int) {
	limit = value
}

func shadowed() {
	table := []string{}
	table = append(table, "b")
}
`,
		"other/other.go": `package other

import "example.test/app/settings"

func configure() {
	settings.Mode = "b"
}
`,
	})
	check := architecture.PackageStateCheck{
		Packages: []string{"..."},
	}
	requireViolations(t, check.Check(codebase),
		"settings.limit is reassigned at settings/settings.go:27",
		"settings.Mode is reassigned at other/other.go:6",
		"settings.registry holds a shared instance",
		"settings.current is declared without a value",
	)

	check.Exceptions = []architecture.StateException{
		{Variable: "settings.limit", Reason: "fixture"},
		{Variable: "settings.Mode", Reason: "fixture"},
		{Variable: "settings.registry", Reason: "fixture"},
		{Variable: "settings.current", Reason: "fixture"},
		{Variable: "settings.table", Reason: "fixture"},
	}
	requireViolations(t, check.Check(codebase),
		"settings.table: is no longer mutable package state")
}

func TestTxPolicyCheckReportsHandlersWithTheWrongTransactionPolicy(t *testing.T) {
	handler := func(isReadOnly string) string {
		return `package orders

import "example.test/app/util/actionx"

var config = actionx.NewConfig("endpoint", ` + isReadOnly + `)
`
	}
	codebase := newFixture(t, map[string]string{
		"action/orders/list_partial.go":  handler("true"),
		"action/orders/edit_dialog.go":   handler("false"),
		"action/orders/save_cmd.go":      handler("false"),
		"action/orders/filter_cmd.go":    handler("true"),
		"action/orders/sort_cmd.go":      handler("true"),
		"action/orders/helpers.go":       handler("true"),
		"action/orders/dynamic_page.go":  handler("isReadOnly"),
		"model/orders/ignored_dialog.go": handler("false"),
	})
	check := architecture.TxPolicyCheck{
		Packages: []string{"action/..."},
		ReadOnlyCommands: []string{
			"action/orders/filter_cmd.go",
			"action/orders/save_cmd.go",
		},
	}
	requireViolations(t, check.Check(codebase),
		"action/orders/edit_dialog.go:5: a dialog is a query and must be read-only",
		"action/orders/sort_cmd.go:5: a command runs in a write transaction",
		"action/orders/helpers.go:5: the file name of a handler must end with",
		"action/orders/dynamic_page.go:5: the read-only flag must be the literal",
		"action/orders/save_cmd.go: is not a read-only command anymore",
	)
}

func TestStructFileCheckReportsStructsOutsideTheirFilesAndMisplacedMethods(t *testing.T) {
	codebase := newFixture(t, map[string]string{
		"orders/order.go": `package orders

type Order struct{}

type orderLine struct{}

type Status int

func (qq Order) Total() int {
	return 0
}
`,
		"orders/http_handler.go": "package orders\n\ntype HTTPHandler struct{}\n",
		"orders/list.go":         "package orders\n\ntype List[T any] struct{}\n",
		"orders/helpers.go": `package orders

type Invoice struct{}

func (qq *Order) Cancel() {}

func (qq *List[T]) Len() int {
	return 0
}

func (qq Status) String() string {
	return ""
}
`,
		"orders/status.gen.go": "// Code generated by enumer; DO NOT EDIT\n\n" +
			"package orders\n\ntype First struct{}\n\ntype Second struct{}\n",
		"orders/zz_generated.go": "// Code generated by fixture. DO NOT EDIT.\n\n" +
			"package orders\n\ntype Third struct{}\n\nfunc (qq Order) Generated() {}\n",
	})
	check := architecture.StructFileCheck{
		Packages: []string{"..."},
	}
	requireViolations(t, check.Check(codebase),
		"orders/order.go:5: declares more than one struct; move orderLine to order_line.go",
		"orders/helpers.go:3: Invoice must be declared in a file named after it; "+
			"rename the file to invoice.go",
		"orders/helpers.go:5: method Order.Cancel belongs in orders/order.go",
		"orders/helpers.go:7: method List.Len belongs in orders/list.go",
	)

	check.Exceptions = []architecture.StructException{
		{Struct: "orders.orderLine", Reason: "fixture"},
		{Struct: "orders.Invoice", Reason: "fixture"},
		{Struct: "orders.HTTPHandler", Reason: "fixture"},
	}
	requireViolations(t, check.Check(codebase),
		"orders/helpers.go:5: method Order.Cancel",
		"orders/helpers.go:7: method List.Len",
		"orders.HTTPHandler: is declared in a file of its own; remove the exception",
	)
}

func TestADRCheckReportsRecordsWithoutDateOrValidStatus(t *testing.T) {
	record := func(header string) string {
		return "# Title\n\n" + header + "\n\n## Context\n"
	}
	codebase := newFixture(t, map[string]string{
		"docs/adrs/2026.01-accepted.md": record("- Date: 2026-01-02\n- Status: accepted"),
		"docs/adrs/2026.02-plain.md":    record("Date: 2026-02-03  \nStatus: proposed"),
		"docs/adrs/2026.03-replaced.md": record(
			"- Date: 2026-03-04\n- Status: superseded by [later](2026.01-accepted.md)",
		),
		"docs/adrs/2026.04-undated.md":  record("- Status: accepted"),
		"docs/adrs/2026.05-done.md":     record("- Date: 2026-05-06\n- Status: implemented"),
		"docs/adrs/2026.06-orphaned.md": record("- Date: 2026-06-07\n- Status: superseded"),
		"docs/adrs/2026.07-dangling.md": record(
			"- Date: 2026-07-08\n- Status: superseded by 2026.09-missing.md",
		),
		"docs/adrs/Decision.md": record("- Date: 2026-08-09\n- Status: accepted"),
	})
	violations, err := architecture.ADRCheck{Dir: "docs/adrs"}.Check(codebase)
	if err != nil {
		t.Fatal(err)
	}
	requireViolations(t, violations,
		"2026.04-undated.md: needs a line \"Date: YYYY-MM-DD\"",
		"2026.05-done.md: status must be proposed, accepted or superseded",
		"2026.06-orphaned.md: a superseded record must name the record that replaces it",
		"2026.07-dangling.md: is superseded by 2026.09-missing.md, which does not exist",
		"Decision.md: must be named YYYY.MM-snake_case_title.md",
	)
}

func TestGoVersionCheckReportsFilesThatNameAnotherVersion(t *testing.T) {
	codebase := newFixture(t, map[string]string{
		"go.mod":        "module example.test/app\n\ngo 1.27.4\n",
		"go.work":       "go 1.27.3\n\nuse .\n",
		"Dockerfile":    "FROM golang:1.26-bookworm AS build\n\nFROM debian:bookworm-slim\n",
		".golangci.yml": "version: \"2\"\n\nrun:\n  go: \"1.27\"\n",
		".github/workflows/lint.yml": `steps:
  - uses: actions/setup-go@v6
    with:
      go-version: '1.27.4'
  - uses: golang/govulncheck-action@v1
    with:
      go-version-input: '1.26'
`,
		".github/workflows/cla.yml": "steps:\n  - uses: contributor-assistant/github-action@v2\n",
	})
	check := architecture.GoVersionCheck{
		Files: []string{
			"go.work",
			"Dockerfile",
			".golangci.yml",
			".github/workflows/*.yml",
			"docker/Dockerfile",
		},
	}
	violations, err := check.Check(codebase)
	if err != nil {
		t.Fatal(err)
	}
	requireViolations(t, violations,
		"go.work:1: names Go 1.27.3, go.mod declares 1.27.4",
		"Dockerfile:1: names Go 1.26, go.mod declares 1.27.4",
		".github/workflows/lint.yml:7: names Go 1.26, go.mod declares 1.27.4",
		"docker/Dockerfile: names no Go version",
	)
}
