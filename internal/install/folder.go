package install

import (
	"fmt"
	"io"
	"io/fs"
	"os"
)

// fromFolder copies a folder, each entry as walkFolder finds it.
func (u *unpacking) fromFolder(source string) error {
	return walkFolder(source, u.folder, func(name string, info fs.FileInfo, content io.Reader) error {
		return u.file(name, info.Mode().Perm()&0o100 != 0, info.Size(), content)
	})
}

// walkFolder reads a package folder through os.Root, so nothing it reads can lie outside it, and refuses any entry
// that is not a regular file or a folder: a link is refused, never followed. Each folder goes to folder, and each file
// to file, read through a single handle that shows it is a regular file.
func walkFolder(source string, folder func(name string) error,
	file func(name string, info fs.FileInfo, content io.Reader) error) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("the package holds a link, %q", name)
		case entry.IsDir():
			return folder(name)
		case !entry.Type().IsRegular():
			return fmt.Errorf("the package holds %q, which is not a regular file", name)
		}
		return readFile(root, name, file)
	})
}

// readFile opens one file through a single handle: what file reads is what that handle shows to be a regular file.
func readFile(root *os.Root, name string, file func(name string, info fs.FileInfo, content io.Reader) error) error {
	handle, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	info, err := handle.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("the package holds %q, which is not a regular file", name)
	}
	return file(name, info, handle)
}
