package architecture_test

import (
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// valuePackages hold enums and value objects. They import nothing from the module, so the
// database schema can use their types.
var valuePackages = []string{
	"model/main/common/...",
	"model/main/filelistpreference",
	"model/tenant/previewconversion",
	"model/tenant/tagging/tagtype",
	"model/tenant/webdavresource",
}

// modelPackagesWithHTTPErrors still return util/e HTTP errors from domain code. New model
// packages return domain errors that the action layer maps, like model/tenant/space; see
// docs/refactorings.md, item 4.
var modelPackagesWithHTTPErrors = []string{
	"model/main/account",
	"model/main/app",
	"model/main/mcpcredential",
	"model/main/signup",
	"model/main/systemconfig",
	"model/main/temporaryfile",
	"model/main/tenant",
	"model/main/tenantuser",
	"model/main/uploadlimit",
	"model/main/webdavcredential",
	"model/tenant/documenttype",
	"model/tenant/file",
	"model/tenant/filesystem",
	"model/tenant/filing",
	"model/tenant/library",
	"model/tenant/property",
	"model/tenant/tagging",
}

// Dependencies point from delivery (server, actions, scheduler) over the domain model down to
// persistence and utilities; see docs/adrs/2026.12-package_layering.md.
func TestPackagesDependOnlyOnLowerLayers(t *testing.T) {
	rules := []architecture.ImportRule{
		{
			Name:      "utilities depend only on utilities",
			Packages:  []string{"util/..."},
			AllowOnly: []string{"util/..."},
			Exceptions: []architecture.ImportException{
				{
					Importer: "util/httpx",
					Imported: "ui/renderable",
					Reason:   "the response writer queues feedback widgets for the router",
				},
			},
		},
		{
			Name: "foundation and value packages import nothing from the module",
			Packages: append([]string{
				"core/ui",
				"encryptor",
				"i18n/...",
				"internal/xberg",
				"pathx",
				"ui/uix/enum/...",
				"ui/uix/route",
				"ui/util",
			}, valuePackages...),
			Deny: []string{"..."},
		},
		{
			Name:     "persistence depends only on value types",
			Packages: []string{"db/..."},
			AllowOnly: append([]string{
				"db/...",
				"encryptor",
				"util/...",
			}, valuePackages...),
			Exceptions: []architecture.ImportException{
				{
					Importer: "db/entmain/schema",
					Imported: "ctxx",
					Reason:   "privacy policies read the request context",
				},
				{
					Importer: "db/enttenant/schema",
					Imported: "ctxx",
					Reason:   "privacy policies read the request context",
				},
			},
		},
		{
			Name:     "request contexts depend only on persistence",
			Packages: []string{"ctxx", "common/tenantdbs"},
			AllowOnly: append([]string{
				"common/tenantdbs",
				"db/...",
				"i18n",
			}, valuePackages...),
			Exceptions: []architecture.ImportException{
				{
					Importer: "ctxx",
					Imported: "model/main/tenantaccess",
					Reason: "MainContext lists the Spaces of every organization an account " +
						"can enter; docs/refactorings.md, item 3",
				},
			},
		},
		{
			Name:      "widgets know neither the domain nor persistence",
			Packages:  []string{"core/ui/...", "ui/renderable"},
			AllowOnly: []string{"core/ui/...", "ctxx", "util/..."},
		},
		{
			Name:     "the domain model does not depend on delivery",
			Packages: []string{"model/..."},
			Deny: []string{
				"action/...",
				"cmd/...",
				"common", // Infra wires the model, not the other way around
				"pluginx",
				"scheduler",
				"server/...",
				"ui/...",
			},
		},
		{
			Name:       "new domain packages return domain errors, not HTTP errors",
			Packages:   []string{"model/..."},
			Deny:       []string{"util/e"},
			Exceptions: httpErrorExceptions(),
		},
		{
			Name:      "plugins extend the UI only",
			Packages:  []string{"pluginx"},
			AllowOnly: []string{"core/ui/widget", "ctxx"},
		},
		{
			Name:     "shared infrastructure does not depend on delivery",
			Packages: []string{"common/...", "internal/..."},
			Deny:     []string{"action/...", "cmd/...", "scheduler", "server/..."},
		},
		{
			Name:     "UI composition does not depend on handlers",
			Packages: []string{"ui/..."},
			Deny:     []string{"action/...", "cmd/...", "scheduler", "server/..."},
		},
		{
			Name:     "browser actions do not depend on the server or background jobs",
			Packages: []string{"action/..."},
			Deny:     []string{"cmd/...", "scheduler", "server/..."},
		},
		{
			Name:     "background jobs are independent of the browser UI",
			Packages: []string{"scheduler"},
			Deny: []string{
				"action/...",
				"cmd/...",
				"core/ui/...",
				"pluginx",
				"server/...",
				"ui/...",
			},
		},
		{
			Name:     "protocol adapters do not depend on browser actions",
			Packages: []string{"server/mcp", "server/webdav"},
			Deny:     []string{"action/...", "scheduler", "ui/..."},
			Exceptions: []architecture.ImportException{
				{
					Importer: "server/mcp",
					Imported: "ui/uix/route",
					Reason:   "tool results link to the document in the browser UI",
				},
			},
		},
		{
			Name:             "only the server package and the entry point compose the server",
			Packages:         []string{"..."},
			ExcludedPackages: []string{".", "server"},
			Deny:             []string{"server/..."},
		},
		{
			Name:     "commands and architecture checks are not imported",
			Packages: []string{"..."},
			Deny:     []string{"architecture/...", "cmd/..."},
		},
	}

	codebase := loadCodebase(t)
	for _, rule := range rules {
		t.Run(rule.Name, func(t *testing.T) {
			requireNoViolations(t, rule.Check(codebase))
		})
	}
}

func httpErrorExceptions() []architecture.ImportException {
	exceptions := make([]architecture.ImportException, 0, len(modelPackagesWithHTTPErrors))
	for _, pkg := range modelPackagesWithHTTPErrors {
		exceptions = append(exceptions, architecture.ImportException{
			Importer: pkg,
			Imported: "util/e",
			Reason:   "not migrated to domain errors yet",
		})
	}
	return exceptions
}
