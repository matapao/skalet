package install

import (
	"fmt"
	"io/fs"
	"os"
)

// fromFolder copies a folder through os.Root, so nothing it reads can lie outside it, and refuses any entry that is
// not a regular file or a folder: a link is refused, never followed.
func (u *unpacking) fromFolder(source string) error {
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
			return u.folder(name)
		case !entry.Type().IsRegular():
			return fmt.Errorf("the package holds %q, which is not a regular file", name)
		}
		return u.copyFile(root, name)
	})
}

// copyFile reads one file through a single handle: what is written is what that handle shows to be a regular file.
func (u *unpacking) copyFile(root *os.Root, name string) error {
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
	return u.file(name, info.Mode().Perm()&0o100 != 0, info.Size(), handle)
}
