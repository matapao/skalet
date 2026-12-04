// Package webui serves the web build embedded in the binary: the launcher's page and those of the build's parts, and
// the modules every app's front serves at /.skalet/ (spaces.js, net.js). skalet-build web writes dist/<variant>/ from web/,
// and the build is committed so `go install` makes a whole Skalet; each variant embeds its own folder only
// (dist_full.go, dist_first.go).
package webui

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
)

// File is one embedded file, with what serving it needs.
type File struct {
	Bytes []byte
	ETag  string
	Type  string
}

var (
	once  sync.Once
	byURL map[string]*File
)

func load() {
	byURL = map[string]*File{}
	_ = fs.WalkDir(dist, built, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			return err
		}
		data, err := dist.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		kind := mime.TypeByExtension(path.Ext(name))
		if path.Ext(name) == ".webmanifest" {
			kind = "application/manifest+json"
		}
		if kind == "" {
			kind = "application/octet-stream"
		}
		byURL[strings.TrimPrefix(name, built+"/")] = &File{data, `"` + hex.EncodeToString(sum[:16]) + `"`, kind}
		return nil
	})
}

// Get returns the embedded file at name, such as "launcher/index.html".
func Get(name string) (*File, bool) {
	once.Do(load)
	file, ok := byURL[name]
	return file, ok
}

// Serve answers with the embedded file at name, or 404. Files are revalidated by their ETag.
func Serve(w http.ResponseWriter, r *http.Request, name string) {
	file, ok := Get(name)
	if !ok || file == nil {
		http.NotFound(w, r)
		return
	}
	header := w.Header()
	header.Set("content-type", file.Type)
	header.Set("cache-control", "no-cache")
	header.Set("etag", file.ETag)
	if r.Header.Get("if-none-match") == file.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	// Not XSS: embedded files with their own content type, nosniff and a CSP.
	// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- the request only picks which embedded file to send
	_, _ = w.Write(file.Bytes) // #nosec G705 -- the request only picks which embedded file to send
}
