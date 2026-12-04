// Package install unpacks an app's package, a folder or an npm-pack .tgz, into a staging folder, with its checks:
// regular files and folders only, no links, no path leaving the package, within size and count limits, and a
// skalet.json that is valid and true to the package.
package install

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"skalet.app/skalet/internal/manifest"
)

// Limits are what a package may hold.
type Limits struct {
	Entries   int   // files and folders
	FileBytes int64 // one file
	Total     int64 // every file, unpacked
	Tarball   int64 // a .tgz as it comes, before gunzip
	Path      int   // characters in a path
	Depth     int   // folders deep
}

// Default are the limits on every package.
var Default = Limits{Entries: 20_000, FileBytes: 100 << 20, Total: 512 << 20, Tarball: 256 << 20, Path: 240, Depth: 32}

// unpacking counts what a package holds as it is written.
type unpacking struct {
	dir string
	// root is dir as the system holds it: every folder and file is made through it, so nothing written can lie
	// outside dir, whatever a name says (checkName refuses such names first).
	root    *os.Root
	limits  Limits
	entries int
	total   int64
	seen    map[string]bool // paths as written, folded to lower case: a name that collides on macOS or Windows
}

// windowsDevices are names Windows gives to devices, which can't be files there.
var windowsDevices = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true, "com1": true, "com2": true,
	"com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true, "lpt1": true,
	"lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// checkName refuses a path that isn't a clean relative path in the package, as every system can hold it.
func (u *unpacking) checkName(name string) error {
	refuse := func(why string) error { return fmt.Errorf("the package holds %q, %s", name, why) }
	switch {
	case name == "" || name == ".":
		return refuse("which is no path")
	case len(name) > u.limits.Path:
		return refuse(fmt.Sprintf("a path over %d characters", u.limits.Path))
	case strings.ContainsAny(name, "\\:\x00") || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }):
		return refuse("with a character paths can't hold everywhere")
	case path.IsAbs(name) || path.Clean(name) != name || !filepath.IsLocal(filepath.FromSlash(name)):
		return refuse("which isn't a clean relative path")
	case strings.Count(name, "/") >= u.limits.Depth:
		return refuse(fmt.Sprintf("more than %d folders deep", u.limits.Depth))
	}
	for part := range strings.SplitSeq(name, "/") {
		base, _, _ := strings.Cut(strings.ToLower(part), ".")
		if part == ".." || windowsDevices[base] || strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") {
			return refuse("with a name a system can't hold")
		}
	}
	return nil
}

func (u *unpacking) claim(name string) error {
	if err := u.checkName(name); err != nil {
		return err
	}
	folded := strings.ToLower(name)
	if u.seen[folded] {
		return fmt.Errorf("the package holds %q twice, or two names that differ only in case", name)
	}
	u.seen[folded] = true
	u.entries++
	if u.entries > u.limits.Entries {
		return fmt.Errorf("the package holds more than %d files and folders", u.limits.Entries)
	}
	return nil
}

func (u *unpacking) folder(name string) error {
	if err := u.claim(name); err != nil {
		return err
	}
	return u.root.MkdirAll(filepath.FromSlash(name), 0o700)
}

// admit claims a file's name and counts its bytes against the limits.
func (u *unpacking) admit(name string, size int64) error {
	if err := u.claim(name); err != nil {
		return err
	}
	if size > u.limits.FileBytes {
		return fmt.Errorf("%q is over %d bytes", name, u.limits.FileBytes)
	}
	if u.total += size; u.total > u.limits.Total {
		return fmt.Errorf("the package is over %d bytes unpacked", u.limits.Total)
	}
	return nil
}

// file writes one regular file within the limits, executable for its owner when it was so in the package.
func (u *unpacking) file(name string, executable bool, size int64, content io.Reader) error {
	if err := u.admit(name, size); err != nil {
		return err
	}
	target := filepath.FromSlash(name)
	if folder := filepath.Dir(target); folder != "." {
		if err := u.root.MkdirAll(folder, 0o700); err != nil {
			return err
		}
	}
	mode := os.FileMode(0o600)
	if executable {
		mode = 0o700
	}
	out, err := u.root.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	written, err := io.Copy(out, io.LimitReader(content, size+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && written != size {
		err = fmt.Errorf("%q changed while it was read", name)
	}
	return err
}

// Unpack copies the package at source, a folder or a .tgz, into dir, which must not exist yet, and returns its
// manifest, checked against what it unpacked. Nothing is left in dir when it fails.
func Unpack(source, dir string) (*manifest.Manifest, error) { return unpack(source, dir, Default) }

func unpack(source, dir string, limits Limits) (m *manifest.Manifest, err error) {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	info, err := os.Stat(source)
	if err != nil {
		return nil, fmt.Errorf("no package at %s", source)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	u := &unpacking{dir: dir, root: root, limits: limits, seen: map[string]bool{}}
	switch {
	case info.IsDir():
		err = u.fromFolder(source)
	case info.Mode().IsRegular():
		err = u.fromTarball(source)
	default:
		err = errors.New("a package is a folder or a .tgz file")
	}
	if err != nil {
		return nil, err
	}
	return Read(dir)
}

// Read reads an unpacked package's manifest and checks it against the package.
func Read(dir string) (*manifest.Manifest, error) { return ReadFS(os.DirFS(dir)) }

// ReadFS is Read of the package pkg holds.
func ReadFS(pkg fs.FS) (*manifest.Manifest, error) {
	data, err := fs.ReadFile(pkg, manifest.File)
	if err != nil {
		return nil, errors.New("the package has no skalet.json at its top")
	}
	m, err := manifest.Parse(data)
	if err != nil {
		return nil, err
	}
	if err := m.Check(pkg); err != nil {
		return nil, err
	}
	return m, nil
}
