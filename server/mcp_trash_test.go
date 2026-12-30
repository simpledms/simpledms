package server

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
)

func TestMCPListsTrashOfItsSpace(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	client := f.connect(t, server.URL+"/mcp")
	f.inSpace(func(sc *ctxx.SpaceContext) {
		for fileID, deletedAt := range map[string]time.Time{
			f.trashedFileID:      time.Now().Add(-time.Hour),
			f.otherTrashedFileID: time.Now().Add(-2 * time.Hour),
		} {
			sc.TTx.File.Update().Where(file.PublicID(entx.NewCIText(fileID))).
				SetDeletedAt(deletedAt).SetDeletedBy(sc.User.ID).
				ExecX(schema.SkipSoftDelete(sc))
		}
	})

	// The first administrator has no name; the web interface shows the email address then.
	f.inSpace(func(sc *ctxx.SpaceContext) {
		sc.User.Update().SetFirstName("").SetLastName("").ExecX(sc)
	})

	page := callMCP(t, client, "list_trash", map[string]any{"limit": 1})
	files := page["files"].([]any)
	if len(files) != 1 || page["has_more"] != true || page["next_offset"] != float64(1) ||
		page["permanent_deletion_allowed"] != true {
		t.Fatalf("unexpected first page: %v", page)
	}
	latest := files[0].(map[string]any)
	if latest["file_id"] != f.trashedFileID || latest["name"] != "trashed.pdf" ||
		latest["deleted_at"] == nil || latest["deleted_by"].(map[string]any)["name"] == "" {
		t.Errorf("unexpected latest file: %v", latest)
	}
	page = callMCP(t, client, "list_trash", map[string]any{"offset": 1})
	files = page["files"].([]any)
	if len(files) != 1 || !hasMCPID(files, "file_id", f.otherTrashedFileID) {
		t.Errorf("unexpected second page: %v", page)
	}
}

func TestMCPDeletesFileInTrashPermanently(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	client := f.connect(t, server.URL+"/mcp")

	deleted := callMCP(t, client, "delete_file_permanently", map[string]any{"file_id": f.trashedFileID})
	if deleted["file_id"] != f.trashedFileID || deleted["name"] != "trashed.pdf" || deleted["deleted"] != true {
		t.Errorf("unexpected result: %v", deleted)
	}
	f.assertRemaining("Inner", "Outer", "kept.pdf", "nested.pdf")

	var foreignFileID string
	f.inTenant(func(tc *ctxx.TenantContext) {
		sc := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().Where(space.Name("Other")).OnlyX(tc))
		foreignFileID = sc.Space.QueryFiles().Where(file.Name("other.pdf")).
			OnlyX(schema.SkipSoftDelete(sc)).PublicID.String()
	})
	for name, fileID := range map[string]string{
		"file that is not in the Trash": f.keptFileID,
		"file of another Space":         foreignFileID,
		"file that is already deleted":  f.trashedFileID,
	} {
		t.Run(name, func(t *testing.T) {
			assertMCPToolErrorCode(
				t, client, "delete_file_permanently", map[string]any{"file_id": fileID},
				"not_found", "The file is not in the Trash anymore.",
			)
		})
	}
	f.assertRemaining("Inner", "Outer", "kept.pdf", "nested.pdf")
}

func TestMCPEmptiesOnlyTheTrashOfItsSpace(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	client := f.connect(t, server.URL+"/mcp")

	if emptied := callMCP(t, client, "empty_trash", nil); emptied["emptied"] != true {
		t.Errorf("unexpected result: %v", emptied)
	}
	f.assertRemaining("kept.pdf")
	f.inTenant(func(tc *ctxx.TenantContext) {
		sc := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().Where(space.Name("Other")).OnlyX(tc))
		if !sc.Space.QueryFiles().Where(file.Name("other.pdf")).ExistX(schema.SkipSoftDelete(sc)) {
			t.Error("the Trash of another Space was emptied")
		}
	})
}

func TestMCPCannotDeletePermanentlyWithoutPermission(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	readOnly := newMCPFixture(t, f.h, "read-only-trash")
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	calls := map[string]map[string]any{
		"delete_file_permanently": {"file_id": f.trashedFileID},
		"empty_trash":             nil,
	}

	t.Run("read-only credential", func(t *testing.T) {
		client := readOnly.connect(t, server.URL+"/mcp")
		callMCP(t, client, "list_trash", nil)
		for tool, arguments := range calls {
			assertMCPToolErrorCode(t, client, tool, arguments, "forbidden", "MCP credential cannot write.")
		}
	})
	t.Run("organization without permanent deletion", func(t *testing.T) {
		f.h.mainDB.ReadWriteConn.Tenant.UpdateOneID(f.tenant.ID).
			SetPermanentDeletionDisabledAt(time.Now()).ExecX(context.Background())
		client := f.connect(t, server.URL+"/mcp")
		before := f.remainingNames()
		for tool, arguments := range calls {
			assertMCPToolErrorCode(
				t, client, tool, arguments,
				"forbidden", "Your organization does not allow deleting files permanently.",
			)
		}
		f.assertRemaining(before...)
		if trash := callMCP(t, client, "list_trash", nil); trash["permanent_deletion_allowed"] != false {
			t.Errorf("Trash claims that permanent deletion is allowed: %v", trash)
		}
	})
}
