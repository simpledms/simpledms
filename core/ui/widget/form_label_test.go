package widget

import "testing"

func TestFieldLabelsWriteTheTermsOfTheAppAsNames(t *testing.T) {
	for identifier, want := range map[string]string{
		"AcceptsInboxTransfers": "Accepts Inbox transfers",
		"AddMeAsSpaceOwner":     "Add me as Space owner",
		"CanReadInbox":          "Can read Inbox",
		"NewFolderName":         "New folder name",
	} {
		if got := LabelFromIdentifier(identifier); got != want {
			t.Errorf("label of %s = %q, want %q", identifier, got, want)
		}
	}
}
