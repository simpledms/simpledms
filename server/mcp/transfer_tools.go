package mcp

import (
	"context"
	"net/http"
	"unicode/utf8"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	"github.com/simpledms/simpledms/util/e"
)

// transferTools exposes moving Inbox files to the Inbox of another Space.
type transferTools struct{}

func newTransferTools() *transferTools {
	return &transferTools{}
}

// listInboxTransferDestinations refuses read-only credentials, because it names other Spaces and
// they cannot transfer a file anyway.
func (qq *transferTools) listInboxTransferDestinations(
	_ context.Context,
	ctx *ctxx.SpaceContext,
	cred *entmain.MCPCredential,
	input InboxTransferDestinationsInput,
) (InboxTransferDestinationsData, error) {
	result := InboxTransferDestinationsData{Destinations: []InboxTransferDestinationData{}}
	if cred.IsReadOnly {
		return result, newReadOnlyCredentialError()
	}
	if err := nilableReferenceError(input.FileID, "File ID"); err != nil {
		return result, err
	}
	limit, err := pageLimit(input.Offset, input.Limit)
	if err != nil {
		return result, err
	}
	spaces, err := filemodel.NewInboxTransferService().Destinations(ctx, input.FileID)
	if err != nil {
		return result, err
	}
	spaces = spaces[min(input.Offset, len(spaces)):]
	spaces, result.HasMore, result.NextOffset = trimPage(spaces, input.Offset, limit)
	for _, spacex := range spaces {
		result.Destinations = append(result.Destinations, InboxTransferDestinationData{
			SpaceID: spacex.PublicID.String(),
			Name:    spacex.Name,
		})
	}
	return result, nil
}

func (qq *transferTools) transferInboxFile(
	_ context.Context,
	ctx *ctxx.SpaceContext,
	_ *entmain.MCPCredential,
	input TransferInboxFileInput,
) (InboxTransferData, error) {
	if err := nilableReferenceError(input.FileID, "File ID"); err != nil {
		return InboxTransferData{}, err
	}
	if err := nilableReferenceError(
		input.DestinationSpaceID, "Destination Space ID",
	); err != nil {
		return InboxTransferData{}, err
	}
	if utf8.RuneCountInString(input.Message) > 50000 {
		return InboxTransferData{}, e.NewHTTPErrorf(
			http.StatusBadRequest, "The message can have up to 50000 characters.",
		)
	}
	destination, err := filemodel.NewInboxTransferService().Transfer(
		ctx, input.FileID, input.DestinationSpaceID, input.Message,
	)
	if err != nil {
		return InboxTransferData{}, err
	}
	return InboxTransferData{
		FileID: input.FileID,
		Destination: InboxTransferDestinationData{
			SpaceID: destination.PublicID.String(),
			Name:    destination.Name,
		},
	}, nil
}
