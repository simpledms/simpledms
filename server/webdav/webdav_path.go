package webdav

import (
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/simpledms/simpledms/util/filenamex"
	"github.com/simpledms/simpledms/util/namex"
)

const (
	// webDAVInbox stays untranslated because configured devices point at it.
	webDAVInbox = "Inbox"
	// webDAVFilesFolder is listed in the credential owner's account language. Every translation
	// is accepted in paths, so a language change does not break a configured client.
	webDAVFilesFolder = "Files"
)

type webDAVPath struct {
	canonical string
	filename  string
	// segments is the path below the Files folder; it is empty for the folder itself.
	segments []string
	isRoot   bool
	isInbox  bool
	// isFile marks a file directly in the Inbox, the only writable file shape.
	isFile bool
	// isFiles marks the read-only Files folder or an entry below it.
	isFiles bool
}

func parseWebDAVPath(req *http.Request, endpointPrefix string, filesFolderNames []string) (webDAVPath, bool) {
	if hasEncodedSeparator(req.URL.EscapedPath()) {
		return webDAVPath{}, false
	}
	if !strings.HasPrefix(req.URL.Path, endpointPrefix) {
		return webDAVPath{}, false
	}
	return parseWebDAVSuffix(strings.TrimPrefix(req.URL.Path, endpointPrefix), filesFolderNames)
}

// parseWebDAVSuffix returns the filename also if the path is only refused because of it.
func parseWebDAVSuffix(suffix string, filesFolderNames []string) (webDAVPath, bool) {
	if suffix == "" || suffix == "/" {
		return webDAVPath{canonical: "/", isRoot: true}, true
	}
	if strings.Contains(suffix, "\\") || strings.ContainsRune(suffix, 0) || !utf8.ValidString(suffix) {
		return webDAVPath{}, false
	}
	for _, r := range suffix {
		if unicode.IsControl(r) {
			return webDAVPath{}, false
		}
	}
	if suffix == "/"+webDAVInbox || suffix == "/"+webDAVInbox+"/" {
		return webDAVPath{canonical: "/" + webDAVInbox + "/", isInbox: true}, true
	}
	folder, rest, _ := strings.Cut(strings.TrimPrefix(suffix, "/"), "/")
	if slices.Contains(filesFolderNames, folder) {
		return parseWebDAVFilesSuffix(rest)
	}
	if !strings.HasPrefix(suffix, "/"+webDAVInbox+"/") || strings.HasSuffix(suffix, "/") {
		return webDAVPath{}, false
	}

	filename := strings.TrimPrefix(suffix, "/"+webDAVInbox+"/")
	if filename == "" || strings.Contains(filename, "/") {
		return webDAVPath{}, false
	}
	storedName := namex.Clean(filename) // see uniqueInboxFilename
	if path.Clean(storedName) != storedName || !filenamex.IsAllowed(storedName) {
		return webDAVPath{filename: filename}, false
	}

	return webDAVPath{
		canonical: "/" + webDAVInbox + "/" + filename,
		filename:  filename,
		isFile:    true,
	}, true
}

// parseWebDAVFilesSuffix accepts nested paths because the Files folder mirrors the Space's
// folder tree. Names are only matched against existing files, never created.
func parseWebDAVFilesSuffix(rest string) (webDAVPath, bool) {
	pathx := webDAVPath{canonical: "/" + webDAVFilesFolder + "/", isFiles: true}
	rest = strings.TrimSuffix(rest, "/")
	if rest == "" {
		return pathx, true
	}
	segments := strings.Split(rest, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return webDAVPath{}, false
		}
	}
	pathx.canonical += rest
	pathx.filename = segments[len(segments)-1]
	pathx.segments = segments
	return pathx, true
}

func parseWebDAVDestination(
	req *http.Request,
	endpointPrefix string,
	filesFolderNames []string,
) (webDAVPath, bool) {
	destination := strings.TrimSpace(req.Header.Get("Destination"))
	if destination == "" {
		return webDAVPath{}, false
	}
	destinationURL, err := url.Parse(destination)
	if err != nil {
		return webDAVPath{}, false
	}
	if destinationURL.Host != "" && !strings.EqualFold(destinationURL.Host, req.Host) {
		return webDAVPath{}, false
	}
	clone := new(http.Request)
	*clone = *req
	clone.URL = destinationURL
	if !destinationURL.IsAbs() {
		clone.URL = &url.URL{Path: destinationURL.Path, RawPath: destinationURL.RawPath}
	}
	return parseWebDAVPath(clone, endpointPrefix, filesFolderNames)
}

func hasEncodedSeparator(escapedPath string) bool {
	escapedPath = strings.ToLower(escapedPath)
	return strings.Contains(escapedPath, "%2f") || strings.Contains(escapedPath, "%5c")
}
