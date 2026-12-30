package file

import (
	"context"
	"log"
	"net/http"
	"path/filepath"
	"strings"

	"entgo.io/ent/dialect/sql"
	"github.com/iancoleman/strcase"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/attribute"
	"github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	mproperty "github.com/simpledms/simpledms/model/tenant/property"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/util/e"
)

type File struct {
	// Data *dm.Files

	// how to handle relations? should also return model.X and not ent.X
	Data *enttenant.File // TODO embed or not? make private?

	// Location string
	// DocumentType *DocumentType
	// Tags         []*tagging.Tag
	// Versions     []*File
	nilableCurrentVersion *storedfilemodel.StoredFile
	nilableParent         *File
}

func NewFile(data *enttenant.File) *File {
	return &File{
		Data: data,
		// data: data,
	}
}

func (qq *File) Filename(ctx ctxx.Context) string {
	// return qq.Data.Name

	filenameElems, err := qq.IdentifyingElements(ctx)
	if err != nil {
		return qq.Data.Name
	}

	for i, elem := range filenameElems {
		// TODO safe enough?
		filenameElems[i] = strcase.ToSnake(elem)
	}

	extensionWithDot := filepath.Ext(qq.Data.Name)
	return strings.Join(filenameElems, "-") + extensionWithDot
}

// default is without document type because it is shown as supporting text
func (qq *File) FilenameInApp(ctx ctxx.Context, withDocumentType bool) string {
	// return qq.Data.Name

	filenameElems, err := qq.IdentifyingElements(ctx)
	if err != nil {
		return qq.Data.Name
	}

	if len(filenameElems) == 0 {
		return qq.Data.Name
	}

	if withDocumentType {
		if len(filenameElems) == 1 {
			return filenameElems[0] + ": " + qq.Data.Name
		}
		return filenameElems[0] + ": " + strings.Join(filenameElems[1:], ", ")
	}

	if len(filenameElems) <= 1 {
		return qq.Data.Name
	}

	// remove leading document type
	return strings.Join(filenameElems[1:], ", ")
}

func (qq *File) IdentifyingElements(ctx ctxx.Context) ([]string, error) {
	// TODO only returns values, but sometimes name is important too...
	//		like for eingangsdatum?

	documentTypex, err := qq.Data.QueryDocumentType().Only(ctx)
	if err != nil {
		if !enttenant.IsNotFound(err) {
			log.Println(err)
		}
		return nil, err
	}

	var filenameElems []string
	filenameElems = append(filenameElems, documentTypex.Name)

	// TODO ordner, user defined or at least date always first
	// TODO define date format?
	for _, assignment := range qq.identifyingPropertyAssignment(ctx) {
		propertym := mproperty.NewProperty(assignment.Edges.Property)
		assignmentm := mproperty.NewPropertyAssignment(assignment)

		if propertym.Data.Type == fieldtype.Checkbox && !assignment.BoolValue {
			// don't add unselected checkboxes
			continue
		}

		value := assignmentm.String(ctx, propertym)
		if strings.TrimSpace(value) == "" {
			continue
		}
		filenameElems = append(filenameElems, value)
	}

	for _, tag := range qq.identifyingTagGroups(ctx) {
		filenameElems = append(filenameElems, tag.Name)
	}

	return filenameElems, nil
}

func (qq *File) identifyingPropertyAssignment(ctx ctxx.Context) []*enttenant.FilePropertyAssignment {
	// TODO check if it has a document type?

	// TODO does this work this way? and if so, is it efficient?
	identifiers := qq.Data.QueryDocumentType().
		QueryAttributes().
		Where(attribute.IsNameGiving(true)).
		QueryProperty().
		IDsX(ctx)
	assignments := qq.Data.QueryPropertyAssignment().
		WithProperty().
		Where(filepropertyassignment.PropertyIDIn(identifiers...)).
		AllX(ctx)

	// TODO ordner
	return assignments
}

func (qq *File) identifyingTagGroups(ctx ctxx.Context) []*enttenant.Tag {
	identifyingGroups := qq.Data.QueryDocumentType().
		QueryAttributes().
		Where(attribute.IsNameGiving(true)).
		QueryTag().
		IDsX(ctx)
	tags := qq.Data.QueryTags().
		Where(tag.GroupIDIn(identifyingGroups...)).
		AllX(ctx)

	return tags
}

func (qq *File) CurrentVersion(ctx context.Context) (*storedfilemodel.StoredFile, error) {
	// TODO is this okay or use a cache in ctx?
	if qq.nilableCurrentVersion != nil {
		return qq.nilableCurrentVersion, nil
	}

	// TODO handle if File is Directory

	version, err := qq.Data.QueryFileVersions().
		Order(fileversion.ByVersionNumber(sql.OrderDesc())).
		WithStoredFile().
		First(ctx)
	if err != nil {
		return nil, err
	}

	qq.nilableCurrentVersion = storedfilemodel.NewStoredFile(version.Edges.StoredFile) // TODO inject factory into ctx?

	return qq.nilableCurrentVersion, nil
}

// Deprecated: panics on error; only kept for widget builders and helpers without an error
// result. Use CurrentVersion.
func (qq *File) CurrentVersionX(ctx context.Context) *storedfilemodel.StoredFile {
	currentVersion, err := qq.CurrentVersion(ctx)
	if err != nil {
		panic(err)
	}
	return currentVersion
}

func (qq *File) Parent(ctx ctxx.Context) (*File, error) {
	if qq.Data.ParentID == 0 {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "File has no parent.")
	}

	// TODO is this okay or use a cache in ctx?
	if qq.nilableParent != nil {
		return qq.nilableParent, nil
	}

	if qq.Data.Edges.Parent != nil {
		qq.nilableParent = NewFile(qq.Data.Edges.Parent)
		return qq.nilableParent, nil
	}

	// TODO does this set Edges?
	parentx := qq.Data.QueryParent().OnlyX(ctx)
	qq.nilableParent = NewFile(parentx)

	return qq.nilableParent, nil
}

func (qq *File) IsZIPArchive(ctx ctxx.Context) bool {
	if qq.Data.IsDirectory {
		return false
	}
	return qq.CurrentVersionX(ctx).IsZIPArchive()
}

func (qq *File) IsMovedToFinalDestination(ctx ctxx.Context) bool {
	return qq.CurrentVersionX(ctx).IsMovedToFinalDestination()
}

func (qq *File) HasOCRSuccess(ctx ctxx.Context) bool {
	return qq.Data.OcrSuccessAt != nil && !qq.Data.OcrSuccessAt.IsZero()
}

func (qq *File) HasOCRMarkdownSuccess(ctx ctxx.Context) bool {
	return qq.Data.OcrMarkdownSuccessAt != nil && !qq.Data.OcrMarkdownSuccessAt.IsZero()
}

// HasLLMText reports whether LLMText has a result.
func (qq *File) HasLLMText(ctx ctxx.Context) bool {
	return qq.HasOCRSuccess(ctx) || qq.HasOCRMarkdownSuccess(ctx)
}

// LLMText prefers the Xberg markdown because it keeps tables; the Tika OCR text is the
// fallback if there is no markdown, for example because Xberg is not configured or does not
// support the format. The bool reports whether the text is markdown.
func (qq *File) LLMText(ctx ctxx.Context) (string, bool) {
	if qq.HasOCRMarkdownSuccess(ctx) && qq.Data.OcrMarkdown != "" {
		return qq.Data.OcrMarkdown, true
	}
	if qq.HasOCRSuccess(ctx) {
		return qq.Data.OcrContent, false
	}
	return qq.Data.OcrMarkdown, true
}

func (qq *File) Size(ctx ctxx.Context) int64 {
	if qq.Data.IsDirectory {
		// TODO is this a good value?
		//		or -1 or size for dir on disk?
		return 0
	}
	return qq.CurrentVersionX(ctx).Data.Size
}
