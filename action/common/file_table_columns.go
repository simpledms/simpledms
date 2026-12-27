package common

import (
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	"github.com/simpledms/simpledms/model/main/filelistpreference"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/util/timex"
)

// FileTableColumns holds the columns of the file table view that the account selected and their
// values for one page of files. Browse and Inbox build their table rows from it.
type FileTableColumns struct {
	preferences     *filelistpreference.FileListPreferences
	spaceColumns    *filelistpreference.SpaceFileListColumns
	propertyColumns []*enttenant.Property
	tagGroupColumns []*enttenant.Tag
	columnData      *fileTableColumnData
}

func NewFileTableColumns(
	ctx ctxx.Context,
	files []*enttenant.File,
	preferences *filelistpreference.FileListPreferences,
) *FileTableColumns {
	spaceColumns := preferences.SpaceColumnsFor(ctx.SpaceCtx().SpaceID)
	propertyColumns := fileTablePropertyColumns(ctx, spaceColumns.PropertyIDs)
	tagGroupColumns := fileTableTagGroupColumns(ctx, spaceColumns.TagGroupIDs)
	return &FileTableColumns{
		preferences:     preferences,
		spaceColumns:    spaceColumns,
		propertyColumns: propertyColumns,
		tagGroupColumns: tagGroupColumns,
		columnData: newFileTableColumnData(
			ctx,
			files,
			preferences,
			spaceColumns,
			propertyColumns,
			tagGroupColumns,
		),
	}
}

func (qq *FileTableColumns) Columns() []*widget.TableColumn {
	columns := []*widget.TableColumn{}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnName) {
		columns = append(columns, &widget.TableColumn{
			Label:     widget.T("Name"),
			NamesRows: true,
		})
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnSource) {
		columns = append(columns, &widget.TableColumn{
			Label: widget.T("Source"),
			Width: "7rem",
		})
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnOriginalFilename) {
		columns = append(columns, &widget.TableColumn{
			Label: widget.T("Filename"),
			Width: "14rem",
		})
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnDocumentType) {
		columns = append(columns, &widget.TableColumn{
			Label: widget.T("Type"),
			Width: "8rem",
		})
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnMetadata) {
		columns = append(columns, &widget.TableColumn{
			Label: widget.T("Metadata"),
			Width: "16rem",
		})
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnDate) {
		columns = append(columns, &widget.TableColumn{
			Label: widget.T("Date"),
			Width: "11.75rem",
		})
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnSize) {
		columns = append(columns, &widget.TableColumn{
			Label:        widget.T("Size"),
			Width:        "6rem",
			IsEndAligned: true,
		})
	}
	if qq.spaceColumns.ShowTags {
		columns = append(columns, &widget.TableColumn{
			Label: widget.T("Tags"),
			Width: "11rem",
		})
	}
	for _, propertyx := range qq.propertyColumns {
		columns = append(columns, &widget.TableColumn{
			Label: widget.Tu(autil.PropertyLabel(propertyx)),
			Width: "10rem",
		})
	}
	for _, tagGroup := range qq.tagGroupColumns {
		columns = append(columns, &widget.TableColumn{
			Label: widget.Tu(tagGroup.Name),
			Width: "10rem",
		})
	}
	return columns
}

// Cells returns the cells of filex in the order of Columns. nameCell is only called when the
// name column is shown because building the name can query the database.
func (qq *FileTableColumns) Cells(
	ctx ctxx.Context,
	filex *enttenant.File,
	nameCell func() *widget.TableCell,
) []*widget.TableCell {
	cells := []*widget.TableCell{}
	hasData := false
	addCell := func(value string) {
		if strings.TrimSpace(value) != "" {
			hasData = true
		}
		cells = append(cells, &widget.TableCell{Child: widget.Tu(value)})
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnName) {
		cells = append(cells, qq.withNarrowTexts(ctx, filex, nameCell()))
		hasData = true
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnSource) {
		if filex.IsDirectory {
			addCell("")
		} else {
			cells = append(cells, &widget.TableCell{Child: autil.FileSourceLabel(filex.Source)})
			hasData = true
		}
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnOriginalFilename) {
		addCell(filex.Name)
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnDocumentType) {
		addCell(qq.columnData.documentTypes[filex.DocumentTypeID])
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnMetadata) {
		addCell(qq.columnData.metadata[filex.ID])
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnDate) {
		addCell(fileTableDate(ctx, filex))
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnSize) {
		addCell(qq.columnData.sizes[filex.ID])
		cells[len(cells)-1].IsEndAligned = true
	}
	if qq.spaceColumns.ShowTags {
		addCell(strings.Join(qq.columnData.tags[filex.ID], ", "))
	}
	for _, propertyx := range qq.propertyColumns {
		addCell(qq.columnData.properties[filex.ID][propertyx.ID])
	}
	for _, tagGroup := range qq.tagGroupColumns {
		addCell(strings.Join(qq.columnData.tagGroups[filex.ID][tagGroup.ID], ", "))
	}
	if len(cells) > 0 && !hasData {
		cells = []*widget.TableCell{{
			Child:   widget.T("No data available."),
			ColSpan: len(cells),
		}}
	}
	return cells
}

// withNarrowTexts summarizes the type, date and size of filex in its name cell, for a table that is
// too narrow for its other columns. It leaves out the columns that the account did not select.
func (qq *FileTableColumns) withNarrowTexts(
	ctx ctxx.Context,
	filex *enttenant.File,
	cell *widget.TableCell,
) *widget.TableCell {
	supportingTexts := []string{}
	documentType := qq.columnData.documentTypes[filex.DocumentTypeID]
	if documentType != "" {
		supportingTexts = append(supportingTexts, documentType)
	}
	if qq.preferences.HasBuiltInColumn(filelistpreference.FileListColumnDate) {
		supportingTexts = append(supportingTexts, fileTableDate(ctx, filex))
	}
	if len(supportingTexts) > 0 {
		cell.NarrowSupportingText = widget.Tu(strings.Join(supportingTexts, " · "))
	}
	if size := qq.columnData.sizes[filex.ID]; size != "" {
		cell.NarrowTrailingText = widget.Tu(size)
	}
	return cell
}

func fileTableDate(ctx ctxx.Context, filex *enttenant.File) string {
	return timex.NewDateTime(filex.CreatedAt).String(ctx.MainCtx().LanguageBCP47)
}

func fileTablePropertyColumns(
	ctx ctxx.Context,
	selectedPropertyIDs []int64,
) []*enttenant.Property {
	if len(selectedPropertyIDs) == 0 {
		return []*enttenant.Property{}
	}
	return ctx.SpaceCtx().TTx.Property.Query().
		Where(property.IDIn(selectedPropertyIDs...)).
		Order(property.ByName()).
		AllX(ctx)
}

func fileTableTagGroupColumns(
	ctx ctxx.Context,
	selectedTagGroupIDs []int64,
) []*enttenant.Tag {
	if len(selectedTagGroupIDs) == 0 {
		return []*enttenant.Tag{}
	}
	return ctx.SpaceCtx().TTx.Tag.Query().
		Where(tag.IDIn(selectedTagGroupIDs...), tag.TypeEQ(tagtype.Group)).
		Order(tag.ByName()).
		AllX(ctx)
}
