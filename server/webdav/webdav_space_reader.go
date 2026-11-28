package webdav

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
)

// webDAVSpaceReader resolves readable DAV paths to DMS files for one request. Every lookup runs
// in a short read-only transaction through the privacy-filtered Space context, so deleted and
// unfinished files stay hidden. Content is streamed afterwards, without a transaction.
type webDAVSpaceReader struct {
	requestCtx *webDAVRequestContext
	// entries caches resolved paths by canonical path, because x/net/webdav stats and opens
	// every listed entry again.
	entries map[string]*webDAVEntry
	// listings caches folder listings, so PROPFIND preflight and the walk share one lookup.
	listings map[string][]os.FileInfo
	// storageCtx carries the tenant's storage identity after the transactions are closed.
	storageCtx *ctxx.SpaceContext
}

func newWebDAVSpaceReader(requestCtx *webDAVRequestContext) *webDAVSpaceReader {
	return &webDAVSpaceReader{
		requestCtx: requestCtx,
		entries:    make(map[string]*webDAVEntry),
		listings:   make(map[string][]os.FileInfo),
	}
}

// entry returns os.ErrNotExist for a path that does not resolve to a readable file or folder.
func (qq *webDAVSpaceReader) entry(pathx webDAVPath) (*webDAVEntry, error) {
	if entry, ok := qq.entries[pathx.canonical]; ok {
		return entry, nil
	}
	var entry *webDAVEntry
	err := qq.withReadContext(func(spaceCtx *ctxx.SpaceContext) error {
		var err error
		entry, err = qq.resolve(spaceCtx, pathx)
		return err
	})
	if err != nil {
		return nil, err
	}
	qq.entries[pathx.canonical] = entry
	return entry, nil
}

func (qq *webDAVSpaceReader) children(pathx webDAVPath) ([]os.FileInfo, error) {
	if infos, ok := qq.listings[pathx.canonical]; ok {
		return infos, nil
	}
	var children []*webDAVEntry
	err := qq.withReadContext(func(spaceCtx *ctxx.SpaceContext) error {
		var err error
		if pathx.isInbox {
			children, err = qq.inboxEntries(spaceCtx)
			return err
		}
		dir, err := qq.resolve(spaceCtx, pathx)
		if err != nil {
			return err
		}
		if !dir.info.isDir {
			return os.ErrInvalid
		}
		children, err = qq.folderEntries(spaceCtx, dir.fileID)
		return err
	})
	if err != nil {
		return nil, err
	}

	infos := make([]os.FileInfo, 0, len(children))
	for _, child := range children {
		childPath, ok := parseWebDAVSuffix(
			path.Join(pathx.canonical, child.info.name),
			qq.requestCtx.handler.filesFolderNames,
		)
		// x/net/webdav fails the whole PROPFIND when a listed name cannot be resolved again,
		// so names the path parser rejects are not listed.
		if !ok || (!childPath.isFile && !childPath.isFiles) {
			continue
		}
		qq.entries[childPath.canonical] = child
		infos = append(infos, child.info)
	}
	qq.listings[pathx.canonical] = infos
	return infos, nil
}

func (qq *webDAVSpaceReader) openFile(entry *webDAVEntry) *webDAVReadFile {
	return &webDAVReadFile{
		info: entry.info,
		open: func() (io.ReadCloser, error) {
			return qq.requestCtx.handler.infra.FileSystem().OpenFile(
				qq.storageCtx,
				storedfilemodel.NewStoredFile(entry.stored),
			)
		},
	}
}

func (qq *webDAVSpaceReader) resolve(spaceCtx *ctxx.SpaceContext, pathx webDAVPath) (*webDAVEntry, error) {
	if pathx.isFile {
		entries, err := qq.inboxEntries(spaceCtx)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.info.name == pathx.filename {
				return entry, nil
			}
		}
		return nil, os.ErrNotExist
	}
	if !pathx.isFiles {
		return nil, os.ErrNotExist
	}

	rootDir, err := spaceCtx.TTx.File.Query().
		Where(file.SpaceID(spaceCtx.Space.ID), file.IsRootDir(true)).
		Only(spaceCtx)
	if err != nil {
		return nil, err
	}
	current := rootDir
	for index, segment := range pathx.segments {
		if !current.IsDirectory {
			return nil, os.ErrNotExist
		}
		current, err = folderChildrenQuery(spaceCtx, current.ID).
			Where(file.Name(segment)).
			Only(spaceCtx)
		if enttenant.IsNotFound(err) {
			return nil, os.ErrNotExist
		}
		if err != nil {
			return nil, err
		}
		if index == len(pathx.segments)-1 {
			if err := loadCurrentVersions(spaceCtx, []*enttenant.File{current}); err != nil {
				return nil, err
			}
		}
	}
	if len(pathx.segments) == 0 {
		return &webDAVEntry{
			info:   webDAVFileInfo{name: qq.requestCtx.filesFolderName, isDir: true},
			fileID: rootDir.ID,
		}, nil
	}
	return newWebDAVEntry(pathx.filename, current)
}

// inboxEntries lists Inbox files oldest first. Inbox names need not be unique: the oldest file
// keeps its name and later ones are listed with their public ID before the extension, so the
// name stays stable while the file is in the Inbox. In the rare case that this name is used too,
// a number is added.
func (qq *webDAVSpaceReader) inboxEntries(spaceCtx *ctxx.SpaceContext) ([]*webDAVEntry, error) {
	query, err := filemodel.NewInboxQuery().Query(spaceCtx, "", "oldestFirst", nil)
	if err != nil {
		return nil, err
	}
	files, err := query.All(spaceCtx)
	if err != nil {
		return nil, err
	}
	if err := loadCurrentVersions(spaceCtx, files); err != nil {
		return nil, err
	}

	names := make(map[string]struct{}, len(files))
	for _, filex := range files {
		names[filex.Name] = struct{}{}
	}
	used := make(map[string]struct{}, len(files))
	entries := make([]*webDAVEntry, 0, len(files))
	for _, filex := range files {
		name := filex.Name
		if _, isUsed := used[name]; isUsed {
			withPublicID := publicIDFilename(filex.Name, filex.PublicID.String())
			name = withPublicID
			for attempt := 2; ; attempt++ {
				_, exists := names[name]
				_, isUsed := used[name]
				if !exists && !isUsed {
					break
				}
				name = numberedFilename(withPublicID, attempt)
			}
		}
		entry, err := newWebDAVEntry(name, filex)
		if err != nil {
			continue
		}
		used[name] = struct{}{}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (qq *webDAVSpaceReader) folderEntries(spaceCtx *ctxx.SpaceContext, folderID int64) ([]*webDAVEntry, error) {
	files, err := folderChildrenQuery(spaceCtx, folderID).
		Order(file.ByName(), file.ByID()).
		All(spaceCtx)
	if err != nil {
		return nil, err
	}
	if err := loadCurrentVersions(spaceCtx, files); err != nil {
		return nil, err
	}
	entries := make([]*webDAVEntry, 0, len(files))
	for _, filex := range files {
		entry, err := newWebDAVEntry(filex.Name, filex)
		if err != nil {
			continue
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (qq *webDAVSpaceReader) withReadContext(fn func(*ctxx.SpaceContext) error) error {
	requestCtx := qq.requestCtx
	mainTx, err := requestCtx.handler.mainDB.Tx(requestCtx, true)
	if err != nil {
		return err
	}
	committedMain := false
	defer rollbackMainTx(mainTx, &committedMain)

	spaceCtx, tenantTx, err := requestCtx.handler.webDAVSpaceContext(
		requestCtx,
		mainTx,
		true,
		requestCtx.credential,
		requestCtx.tenantPublicID,
		requestCtx.spacePublicID,
		true,
		nil,
	)
	if err != nil {
		return err
	}
	committedTenant := false
	defer rollbackTenantTx(tenantTx, &committedTenant)

	if err := fn(spaceCtx); err != nil {
		return err
	}
	if err := mainTx.Commit(); err != nil {
		return err
	}
	committedMain = true
	if err := tenantTx.Commit(); err != nil {
		return err
	}
	committedTenant = true
	qq.storageCtx = uploadPhaseContext(spaceCtx)
	return nil
}

// publicIDFilename adds the public ID before the extension: scan.pdf becomes scan.<id>.pdf.
func publicIDFilename(filename string, publicID string) string {
	ext := filepath.Ext(filename)
	return strings.TrimSuffix(filename, ext) + "." + publicID + ext
}

// folderChildrenQuery matches the Files tree: non-Inbox children of one folder. Names are unique
// there, see the File name index.
func folderChildrenQuery(spaceCtx *ctxx.SpaceContext, folderID int64) *enttenant.FileQuery {
	return spaceCtx.TTx.File.Query().Where(
		file.SpaceID(spaceCtx.Space.ID),
		file.ParentID(folderID),
		file.IsInInbox(false),
		file.DeletedAtIsNil(),
	)
}

// loadCurrentVersions sets each file's versions with their stored files. It loads in chunks,
// because a Space without folders can hold more files in one folder than SQLite accepts as
// bound parameters in an eager-loading IN clause.
func loadCurrentVersions(spaceCtx *ctxx.SpaceContext, files []*enttenant.File) error {
	const chunkSize = 1000
	byID := make(map[int64]*enttenant.File, len(files))
	for _, filex := range files {
		filex.Edges.FileVersions = nil
		byID[filex.ID] = filex
	}
	for chunk := range slices.Chunk(files, chunkSize) {
		ids := make([]int64, 0, len(chunk))
		for _, filex := range chunk {
			if !filex.IsDirectory {
				ids = append(ids, filex.ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		versions, err := spaceCtx.TTx.FileVersion.Query().
			Where(fileversion.FileIDIn(ids...)).
			WithStoredFile().
			All(spaceCtx)
		if err != nil {
			return err
		}
		for _, version := range versions {
			filex := byID[version.FileID]
			filex.Edges.FileVersions = append(filex.Edges.FileVersions, version)
		}
	}
	return nil
}
