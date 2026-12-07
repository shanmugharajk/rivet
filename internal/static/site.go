package static

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"syscall"
)

var errNotFile = errors.New("not a regular file")

// Site serves the files in one folder. Nothing outside the folder can be reached.
type Site struct {
	dir string
}

// NewSite serves dir, which must be a folder.
func NewSite(dir string) (*Site, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		return nil, fmt.Errorf("%s: not a folder", dir)
	}

	return &Site{dir: dir}, nil
}

func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Opened per request, so a folder replaced on disk is picked up at once.
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		http.Error(w, "site unavailable", http.StatusServiceUnavailable)
		return
	}
	defer root.Close()

	serve(w, r, root, fileName(r.URL.Path))
}

// serve answers with the file for name, or a folder's index.html.
func serve(w http.ResponseWriter, r *http.Request, root *os.Root, name string) {
	if isHidden(name) {
		notFound(w, r, root)
		return
	}

	if info, err := root.Stat(name); err == nil && info.IsDir() {
		if !strings.HasSuffix(r.URL.Path, "/") {
			redirectToFolder(w, r, name)
			return
		}

		name = path.Join(name, "index.html")
	}

	file, info, err := openFile(root, name)
	if err != nil {
		notFound(w, r, root)
		return
	}
	defer file.Close()

	setHeaders(w, name)
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// isHidden reports whether any part of name starts with a dot (.env, .git),
// except .well-known, which the web uses for standard files.
func isHidden(name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") && part != "." && part != ".well-known" {
			return true
		}
	}

	return false
}

// notFound answers 404, with the site's own 404.html if it has one.
func notFound(w http.ResponseWriter, r *http.Request, root *os.Root) {
	file, _, err := openFile(root, "404.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()

	setHeaders(w, "404.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)

	if r.Method != http.MethodHead {
		io.Copy(w, file)
	}
}

// redirectToFolder sends /docs to /docs/, so links in its index.html
// resolve inside the folder.
func redirectToFolder(w http.ResponseWriter, r *http.Request, name string) {
	// Built from the clean name: "//evil.com/" would send the browser to another host.
	// url.URL escapes it: a folder "a?b" must not end the path at its "?".
	target := url.URL{Path: "/" + name + "/", RawQuery: r.URL.RawQuery}

	http.Redirect(w, r, target.String(), http.StatusMovedPermanently)
}

// openFile opens name only if it is a regular file.
func openFile(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	// Don't wait: some special files (pipes, made with mkfifo) make open hang forever; we refuse them below.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}

	// Stat the handle, not the name: the file checked is the file served.
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}

	if !info.Mode().IsRegular() {
		file.Close()
		return nil, nil, errNotFile
	}

	return file, info, nil
}

func setHeaders(w http.ResponseWriter, name string) {
	w.Header().Set("Cache-Control", cacheControl(name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

// cacheControl makes browsers revalidate HTML every time, and keep the rest for five minutes.
func cacheControl(name string) string {
	if path.Ext(name) == ".html" {
		return "no-cache"
	}

	return "public, max-age=300"
}

// fileName turns a URL path into a name inside the folder:
// "/css/site.css" → "css/site.css", "/" → ".".
func fileName(urlPath string) string {
	name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if name == "" {
		return "."
	}

	return name
}
