package architecture_test

import (
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// See "Command / Query UI Flow" in AGENTS.md: pages, dialogs, and partials are queries and use
// read-only transactions.
func TestQueriesRunReadOnlyAndCommandsWrite(t *testing.T) {
	check := architecture.TxPolicyCheck{
		Packages: []string{"action/..."},
		// Filter and chooser interactions keep their state in the URL and stay queries
		// although their names say Cmd; docs/adrs/2026.10-command_query_ui_flow.md.
		ReadOnlyCommands: []string{
			"action/browse/change_dir_cmd.go",
			"action/browse/reset_filters_cmd.go",
			"action/browse/toggle_document_type_filter_cmd.go",
			"action/browse/toggle_file_type_filter_cmd.go",
			"action/browse/toggle_property_filter_cmd.go",
			"action/browse/toggle_tag_filter_cmd.go",
			"action/managetags/toggle_tag_group_cmd.go",
		},
	}
	requireNoViolations(t, check.Check(loadCodebase(t)))
}
