package filesystem

import (
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/entx"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/filenamex"
	"github.com/simpledms/simpledms/util/namex"
)

// Deprecated: use S3FileSystem instead
type FileSystem struct {
	fileTree *FileTree
}

// Deprecated: use S3FileSystem instead
func NewFileSystem() *FileSystem {
	return &FileSystem{
		fileTree: NewFileTree(),
	}
}

func (qq *FileSystem) FileTree() *FileTree {
	if qq.fileTree == nil {
		qq.fileTree = NewFileTree()
	}
	return qq.fileTree
}

// TODO public ID or private ID?
// returns last created dir
func (qq *FileSystem) MakeDirAllIfNotExists(ctx ctxx.Context, currentParentDir *enttenant.File, pathToCreate string) (*enttenant.File, error) {
	if !ctx.SpaceCtx().Space.IsFolderMode {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Folder mode is not enabled.")
	}

	pathToCreate = filepath.Clean(pathToCreate)
	// filepath.SplitList uses filepath.ListSeparator, thus not the same
	// TODO correct that os specific? for unzip it seems so because paths are handled on server
	pathElems := strings.Split(pathToCreate, string(filepath.Separator))

	for _, pathElem := range pathElems {
		// MakeDir stores the name like this
		pathElem = namex.Clean(pathElem)
		if pathElem == "" || pathElem == "." {
			continue
		}

		newCurrentDirx, err := ctx.TenantCtx().TTx.File.Query().
			Where(
				file.SpaceID(ctx.SpaceCtx().Space.ID),
				file.ParentID(currentParentDir.ID),
				file.Name(pathElem),
			).
			Only(ctx)
		if err != nil && !enttenant.IsNotFound(err) {
			log.Println(err)
			return nil, err
		}

		if enttenant.IsNotFound(err) {
			newCurrentDir, err := qq.MakeDir(ctx, currentParentDir.PublicID.String(), pathElem)
			if err != nil {
				log.Println(err)
				return nil, err
			}
			currentParentDir = newCurrentDir.Data
			continue
		} else {
			// TODO good? correct location
			if !newCurrentDirx.IsDirectory {
				return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Path element is a file, not a folder.")
			}
		}

		currentParentDir = newCurrentDirx
	}

	return currentParentDir, nil
}

// TODO public ID or private ID?
func (qq *FileSystem) MakeDir(ctx ctxx.Context, parentDirID string, newDirName string) (*filemodel.File, error) {
	if !ctx.SpaceCtx().Space.IsFolderMode {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Folder mode is not enabled.")
	}

	newDirName = namex.Clean(newDirName)
	if newDirName == "." || filepath.Clean(newDirName) != newDirName ||
		!filenamex.IsAllowed(newDirName) {
		log.Println("filename is not allowed", newDirName)
		return nil, NewFilenameError(newDirName)
	}

	parentDir, err := ctx.TenantCtx().TTx.File.Query().Where(
		file.SpaceID(ctx.SpaceCtx().Space.ID),
		file.PublicID(entx.NewCIText(parentDirID)),
	).Only(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	if !parentDir.IsDirectory {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Parent is not a folder.")
	}

	// FIXME case sensitivy
	exists, err := parentDir.QueryChildren().Where(file.Name(newDirName)).Exist(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	if exists {
		log.Println("duplicate file", newDirName)
		return nil, newNameTakenError(newDirName)
	}

	// FIXME handle transaction or let indexer handle such situations?
	filex, err := ctx.TenantCtx().TTx.File.Create().
		SetName(newDirName).
		SetIsDirectory(true).
		SetIndexedAt(time.Now()).
		// TODO take mode time from uploadedFile if possible at all
		SetModifiedAt(time.Now()).
		SetParentID(parentDir.ID).
		SetSpaceID(ctx.SpaceCtx().Space.ID).
		Save(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return filemodel.NewFile(filex), nil
}

// TODO name Move or Rename to be more consistent with FS interface?
func (qq *FileSystem) Move(
	ctx ctxx.Context,
	destDir, filex *filemodel.File,
	newFilename string,
	dirNameToCreate string, // TODO name?
) (*filemodel.File, error) {
	if !ctx.SpaceCtx().Space.IsFolderMode {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Folder mode is not enabled.")
	}

	if !destDir.Data.IsDirectory {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Destination is not a folder.")
	}
	if newFilename != "" {
		var err error
		newFilename, err = namex.Normalize(newFilename)
		if err != nil {
			return nil, err
		}
		if newFilename == "." || filepath.Clean(newFilename) != newFilename ||
			!filenamex.IsAllowed(newFilename) {
			return nil, NewFilenameError(newFilename)
		}
	}
	if filex.Data.ID == destDir.Data.ID {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Cannot move a folder into itself.")
	}
	// Inbox files may already reference the destination folder; filing them still
	// changes their lifecycle even when no parent change is necessary.
	if filex.Data.ParentID == destDir.Data.ID && !filex.Data.IsInInbox && dirNameToCreate == "" {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "This is already the current location.")
	}

	if dirNameToCreate != "" {
		newDir, err := qq.MakeDir(ctx, destDir.Data.PublicID.String(), dirNameToCreate)
		if err != nil {
			log.Println(err)
			return nil, err
		}
		destDir = newDir
	}

	if !destDir.Data.IsDirectory {
		log.Println("not a directory")
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Destination is not a folder.")
	}

	isDescendant, err := qq.FileTree().IsDescendantOf(ctx, destDir.Data.ID, filex.Data.ID)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	if isDescendant {
		log.Println("cannot move file into child directory")
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Cannot move a folder into one of its subfolders.")
	}

	fileUpdate := filex.Data.Update()
	if destDir.Data.ID != filex.Data.ParentID {
		fileUpdate.SetParent(destDir.Data)
	}
	if newFilename != "" {
		fileUpdate.SetName(newFilename)
	}

	// returns new pointer, thus must be returned to caller
	// TODO not very nice solution
	filexx, err := fileUpdate.Save(ctx)
	if err != nil {
		log.Println(err)
		if enttenant.IsConstraintError(err) {
			if newFilename == "" {
				newFilename = filex.Data.Name
			}
			return nil, newNameTakenError(newFilename)
		}
		return nil, err
	}

	return filemodel.NewFile(filexx), nil
}

func (qq *FileSystem) Rename(ctx ctxx.Context, filex *filemodel.File, newFilename string) (*filemodel.File, error) {
	// TODO block in non folder mode?

	if filex.Data.IsRootDir {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "The root folder cannot be renamed.")
	}
	newFilename, err := namex.Normalize(newFilename)
	if err != nil {
		return nil, err
	}
	if newFilename == "." || filepath.Clean(newFilename) != newFilename ||
		!filenamex.IsAllowed(newFilename) {
		return nil, NewFilenameError(newFilename)
	}
	if filex.Data.Name == newFilename {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "The name has not changed.")
	}

	// returns new pointer, thus must be returned to caller
	filexx, err := filex.Data.Update().SetName(newFilename).Save(ctx)
	if err != nil {
		log.Println(err)
		if enttenant.IsConstraintError(err) {
			return nil, newNameTakenError(newFilename)
		}
		return nil, err
	}

	return filemodel.NewFile(filexx), nil
}
