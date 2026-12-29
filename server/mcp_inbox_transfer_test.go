package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/documentnote"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/spaceuserassignment"
	"github.com/simpledms/simpledms/db/enttenant/tagassignment"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
)

func TestMCPTransfersInboxFileToAnotherSpace(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	client := f.connect(t, server.URL+"/mcp")
	callMCP(t, client, "create_and_assign_tag", map[string]any{
		"file_id": f.fileID, "name": "Urgent", "type": "Simple",
	})
	callMCP(t, client, "create_document_note", map[string]any{
		"file_id": f.fileID, "title": "Before", "body": "Kept",
	})

	destinations := callMCP(t, client, "list_inbox_transfer_destinations", map[string]any{
		"file_id": f.fileID,
	})["destinations"]
	if !hasMCPID(destinations, "space_id", f.otherSpaceID) || hasMCPID(destinations, "space_id", f.spaceID) {
		t.Fatalf("unexpected destinations: %v", destinations)
	}
	arguments := map[string]any{
		"file_id": f.fileID, "destination_space_id": f.otherSpaceID, "message": "Please check",
	}
	transferred := callMCP(t, client, "transfer_inbox_file", arguments)
	destination := transferred["destination"].(map[string]any)
	if transferred["file_id"] != f.fileID || destination["space_id"] != f.otherSpaceID ||
		destination["name"] != "Other" {
		t.Errorf("unexpected result: %v", transferred)
	}

	f.inTenant(func(tc *ctxx.TenantContext) {
		sc := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().Where(space.Name("Other")).OnlyX(tc))
		filex := sc.Space.QueryFiles().Where(file.PublicID(entx.NewCIText(f.fileID))).OnlyX(sc)
		if !filex.IsInInbox {
			t.Error("transferred file is not in the Inbox")
		}
		if sc.TTx.TagAssignment.Query().Where(tagassignment.FileID(filex.ID)).ExistX(sc) {
			t.Error("transferred file kept a Tag of the old Space")
		}
		bodies := sc.TTx.DocumentNote.Query().Where(documentnote.FileID(filex.ID)).
			Order(documentnote.ByID()).Select(documentnote.FieldBody).StringsX(sc)
		if strings.Join(bodies, ", ") != "Kept, Please check" {
			t.Errorf("notes = %v, want the old note and the message", bodies)
		}
	})
	// The credential belongs to the old Space only.
	for tool, arguments := range map[string]map[string]any{
		"get_file":                         {"file_id": f.fileID},
		"list_inbox_transfer_destinations": {"file_id": f.fileID},
		"transfer_inbox_file":              arguments,
	} {
		assertMCPToolErrorCode(t, client, tool, arguments, "not_found", "not found")
	}
}

func TestMCPRejectsInvalidInboxTransfer(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	readOnly := newMCPFixture(t, f.h, "read-only-transfer")
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	client := f.connect(t, server.URL+"/mcp")
	transfer := func(fileID, destinationID, message string) map[string]any {
		return map[string]any{
			"file_id": fileID, "destination_space_id": destinationID, "message": message,
		}
	}

	for name, call := range map[string]struct {
		arguments     map[string]any
		code, message string
	}{
		"unknown destination": {
			transfer(f.fileID, "unknown", ""), "not_found", "Destination Inbox is unavailable.",
		},
		"own Space": {
			transfer(f.fileID, f.spaceID, ""), "not_found", "Destination Inbox is unavailable.",
		},
		"Space of another organization": {
			transfer(f.fileID, readOnly.spaceID, ""), "not_found", "Destination Inbox is unavailable.",
		},
		"filed file": {
			transfer(f.keptFileID, f.otherSpaceID, ""),
			"invalid_input", "Only files in the Inbox can be transferred.",
		},
		"file in the Trash": {
			transfer(f.trashedFileID, f.otherSpaceID, ""),
			"invalid_input", "Only files in the Inbox can be transferred.",
		},
		"long message": {
			transfer(f.fileID, f.otherSpaceID, strings.Repeat("ä", 50001)),
			"invalid_input", "up to 50000 characters",
		},
	} {
		t.Run(name, func(t *testing.T) {
			assertMCPToolErrorCode(t, client, "transfer_inbox_file", call.arguments, call.code, call.message)
		})
	}
	t.Run("read-only credential", func(t *testing.T) {
		client := readOnly.connect(t, server.URL+"/mcp")
		assertMCPToolErrorCode(
			t, client, "transfer_inbox_file", transfer(readOnly.fileID, f.otherSpaceID, ""),
			"forbidden", "MCP credential cannot write.",
		)
		assertMCPToolErrorCode(
			t, client, "list_inbox_transfer_destinations", map[string]any{"file_id": readOnly.fileID},
			"forbidden", "MCP credential cannot write.",
		)
	})
	callMCP(t, client, "get_file", map[string]any{"file_id": f.fileID})
}

// Users who are not members of a Space can send files there only if its Inbox accepts transfers.
func TestMCPTransfersToForeignInboxOnlyIfItAcceptsTransfers(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	client := f.connect(t, server.URL+"/mcp")
	f.inTenant(func(tc *ctxx.TenantContext) {
		otherSpace := tc.TTx.Space.Query().Where(space.Name("Other")).OnlyX(tc)
		tc.TTx.SpaceUserAssignment.Delete().Where(
			spaceuserassignment.SpaceID(otherSpace.ID), spaceuserassignment.UserID(tc.User.ID),
		).ExecX(ctxx.NewSpaceContext(tc, otherSpace))
		tc.TTx.User.UpdateOneID(tc.User.ID).SetRole(tenantrole.User).ExecX(tc)
	})
	listed := func() bool {
		return hasMCPID(callMCP(t, client, "list_inbox_transfer_destinations", map[string]any{
			"file_id": f.fileID,
		})["destinations"], "space_id", f.otherSpaceID)
	}
	arguments := map[string]any{"file_id": f.fileID, "destination_space_id": f.otherSpaceID}

	if listed() {
		t.Error("an Inbox that accepts no transfers is listed")
	}
	assertMCPToolErrorCode(
		t, client, "transfer_inbox_file", arguments, "not_found", "Destination Inbox is unavailable.",
	)

	allowSpace := func(tc *ctxx.TenantContext) {
		tc.TTx.User.UpdateOneID(tc.User.ID).SetRole(tenantrole.Owner).ExecX(tc)
	}
	f.inTenant(allowSpace)
	f.inTenant(func(tc *ctxx.TenantContext) {
		tc.TTx.Space.Update().Where(space.Name("Other")).SetAcceptsInboxTransfers(true).ExecX(tc)
		tc.TTx.User.UpdateOneID(tc.User.ID).SetRole(tenantrole.User).ExecX(tc)
	})
	if !listed() {
		t.Error("an Inbox that accepts transfers is not listed")
	}
	callMCP(t, client, "transfer_inbox_file", arguments)
}
