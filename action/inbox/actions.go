package inbox

import (
	"github.com/simpledms/simpledms/action/browse"
	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type Actions struct {
	Browse *browse.Actions // TODO get rid of?

	InboxRootPage          *InboxRootPage
	InboxWithSelectionPage *InboxWithSelectionPage

	InboxPage *InboxPage

	ListFilesPartial    *FilesListPartial
	FileListItemPartial *FileListItemPartial
	FileMetadataPartial *FileMetadataPartial
	SourceFilterDialog  *SourceFilterDialog

	ListInboxAssignmentSuggestionsPartial *ListInboxAssignmentSuggestionsPartial
	AssignmentDirectoryListItemPartial    *AssignmentDirectoryListItemPartial
	AssignFileCmd                         *AssignFileCmd

	FilePartial        *FilePartial
	FileTabsPartial    *FileTabsPartial
	MoveFileCmd        *MoveFileCmd
	TransferFileCmd    *TransferFileCmd
	TransferFileDialog *TransferFileDialog
	// FileContextMenuPartial is separate from Browse's because Inbox files have other actions.
	FileContextMenuPartial *acommon.FileContextMenuPartial
	UploadFileCmd          *UploadFileCmd
	MarkAsDoneCmd          *MarkAsDoneCmd
	ConsumeUploadsCmd      *ConsumeUploadsCmd
}

func NewActions(
	infra *common.Infra,
	browseActions *browse.Actions,
) *Actions {
	actions := new(Actions)

	/*db := infra.UnsafeDB()
	ctx := context.Background()*/

	*actions = Actions{
		Browse: browseActions,

		InboxRootPage:          NewInboxRootPage(infra, actions),
		InboxWithSelectionPage: NewInboxWithSelectionPage(infra, actions),

		InboxPage: NewInboxPage(infra, actions),

		ListFilesPartial:                      NewListFilesPartial(infra, actions),
		FileListItemPartial:                   NewFileListItemPartial(infra, actions),
		SourceFilterDialog:                    NewSourceFilterDialog(infra, actions),
		ListInboxAssignmentSuggestionsPartial: NewListInboxAssignmentSuggestionsPartial(infra, actions),
		AssignmentDirectoryListItemPartial:    NewAssignmentDirectoryListItemPartial(infra, actions),
		AssignFileCmd:                         NewAssignFileCmd(infra, actions),

		FilePartial:        NewFilePartial(infra, actions),
		FileTabsPartial:    NewFileTabsPartial(infra, actions),
		MoveFileCmd:        NewMoveFileCmd(infra, actions),
		TransferFileCmd:    NewTransferFileCmd(actions),
		TransferFileDialog: NewTransferFileDialog(infra, actions),

		FileContextMenuPartial: acommon.NewFileContextMenuPartial(
			infra,
			actions.Route("file-context-menu-partial"),
			NewFileContextMenuWidget(actions).Widget,
		),
		UploadFileCmd: NewUploadFileCmd(infra, actions),

		MarkAsDoneCmd:     NewMarkAsDoneCmd(infra, actions),
		ConsumeUploadsCmd: NewConsumeUploadsCmd(infra),
	}

	// uses actions in constructor, thus outside
	actions.FileMetadataPartial = NewFileMetadataPartial(infra, actions)

	return actions
}

func (qq *Actions) Route(path string) string {
	return route.InboxActionsRoute() + path
}
