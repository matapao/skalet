package tasksandbox

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

// File is one of the files of its folder an app's page gives a turn: its path there, the name it is shown by (the
// path's last part when none), and its MIME type.
type File struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
	Type string `json:"type,omitempty"`
}

// Limits of the files a turn is given, held by the service to an app's request and by Run to what it starts.
const (
	// MaxFiles is how many one turn is given: what a person attaches to one request, each a line of the prompt.
	MaxFiles = 32
	// MaxFilePathBytes is a file's path in its folder: as long as macOS lets a whole path be (PATH_MAX).
	MaxFilePathBytes = 1024
	// MaxFileNameBytes is the name a file is shown by: as long as a file system lets a file's own name be (NAME_MAX).
	MaxFileNameBytes = 255
	// MaxFileTypeBytes is a file's MIME type: RFC 6838's longest, 127 characters each for its type and subtype, and
	// the slash.
	MaxFileTypeBytes = 255
)

// CheckFiles is why a turn can't be given files, or nil: each is a regular file in the folder root holds, by a path
// below it that goes through no link, named as a page's folderFiles names one (slashes between its parts, no . or ..,
// no backslash or colon).
func CheckFiles(root *os.Root, files []File) error {
	if len(files) > MaxFiles {
		return fmt.Errorf("a turn is given at most %d files", MaxFiles)
	}
	for _, f := range files {
		switch {
		case f.Path == "" || len(f.Path) > MaxFilePathBytes:
			return fmt.Errorf("a file's path is from 1 byte to %d bytes", MaxFilePathBytes)
		case len(f.Name) > MaxFileNameBytes || strings.ContainsFunc(f.Name, unicode.IsControl):
			return fmt.Errorf("a file's name is at most %d bytes, with no control characters", MaxFileNameBytes)
		case len(f.Type) > MaxFileTypeBytes:
			return fmt.Errorf("a file's type is at most %d bytes", MaxFileTypeBytes)
		case !fs.ValidPath(f.Path) || strings.ContainsAny(f.Path, `\:`):
			return fmt.Errorf("%q isn't a clean path below the turn's folder", f.Path)
		case Linked(root, f.Path):
			return fmt.Errorf("%q is reached through a link", f.Path)
		}
		info, err := root.Lstat(f.Path)
		switch {
		case err != nil:
			return fmt.Errorf("%q isn't in the turn's folder", f.Path)
		case info.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%q is a link", f.Path)
		case !info.Mode().IsRegular():
			return fmt.Errorf("%q isn't a regular file", f.Path)
		}
	}
	return nil
}

// told is the prompt a turn's runtime gets: on a session's first turn given files, the person's words, a blank line,
// then each file as a Markdown link to it, a line each; else the words alone. The links are the app's request, and
// nothing of Skalet's own.
func told(t Turn, task string) string {
	if t.Resume || len(t.Files) == 0 {
		return t.Prompt
	}
	links := make([]string, 0, len(t.Files))
	for _, f := range t.Files {
		name := f.Name
		if name == "" {
			name = path.Base(f.Path)
		}
		links = append(links, "["+linkText.Replace(name)+"]("+fileURL(task, f.Path)+")")
	}
	return t.Prompt + "\n\n" + strings.Join(links, "\n")
}

// linkText escapes what in a name would end a link's text, or bind tighter than its brackets: a backslash, the
// brackets, a code span's backtick, and an autolink's or an HTML tag's angle brackets.
var linkText = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`, "`", "\\`", `<`, `\<`, `>`, `\>`)

// fileURL is the file: URL of a file in task, its path escaped as a URL's is, parentheses and spaces included.
func fileURL(task, name string) string {
	at := filepath.ToSlash(filepath.Join(task, filepath.FromSlash(name)))
	if !strings.HasPrefix(at, "/") {
		at = "/" + at // a drive's path, C:/...
	}
	return (&url.URL{Scheme: "file", Path: at}).String()
}

// pictureTypes are the files Codex also takes as images.
var pictureTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// pictures are the paths of the pictures among a session's first turn's files, for Codex's --image. That option splits
// its value at commas, so a picture whose path has one is told by its link alone.
func pictures(t Turn, task string) []string {
	if t.Resume {
		return nil
	}
	var at []string
	for _, f := range t.Files {
		file := filepath.Join(task, filepath.FromSlash(f.Path))
		if pictureTypes[strings.ToLower(f.Type)] && !strings.Contains(file, ",") {
			at = append(at, file)
		}
	}
	return at
}
