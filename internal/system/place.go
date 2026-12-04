package system

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"
)

// An administrator's install writes in folders another account controls: the person's account folder, in their home,
// and Skalet's own user's folders. That account may change a path between a check and the change (a link put where a
// folder was), so nothing there goes by path: each folder is opened from the one above it and held (os.Root, which
// never leaves the folder it starts from), checked to be its owner's, and given its owner and mode on itself; a file
// is written new under a random name (O_EXCL, which no link passes), given its owner and mode while it is open, and
// renamed into place within the same folder, which replaces a link there rather than follows it.

// Owner is who a placed file or folder belongs to: a user and a group by number, or by name where an earlier step
// makes them (Linux's skalet), looked up as the step runs. None on Windows, where a folder's rights come from above.
type Owner struct{ User, Group string }

// Placed is a file or folder a step puts below Under: Under is opened as it is (the person's home, or Skalet's folder,
// which only their owner or an administrator may change), and Path, '/'-separated below it, one folder at a time.
type Placed struct {
	Under string
	Path  string
	Owner Owner
}

// Full is the placed path, as --dry-run prints it.
func (p Placed) Full() string {
	if strings.Contains(p.Under, `\`) && !strings.Contains(p.Under, "/") {
		return p.Under + `\` + strings.ReplaceAll(p.Path, "/", `\`)
	}
	return p.Under + "/" + p.Path
}

// placedFolderMode and placedFileMode are every folder and file a step places: its owner's alone, as the owner's
// token and its hash are.
const (
	placedFolderMode = 0o700
	placedFileMode   = 0o600
)

// sharedMode is the folder of Skalet's program and the program: anyone reads and runs them, as Skalet's own user does,
// and only their owner changes them.
const sharedMode = 0o755

// ids are an Owner's numbers, as the step runs; set is false for none.
type ids struct {
	uid, gid int
	set      bool
}

func lookup(o Owner) (ids, error) {
	if o.User == "" {
		return ids{}, nil
	}
	uid, err := strconv.Atoi(o.User)
	if err != nil {
		u, lookupErr := user.Lookup(o.User)
		if lookupErr != nil {
			return ids{}, fmt.Errorf("no user %s here: %w", o.User, lookupErr)
		}
		if uid, err = strconv.Atoi(u.Uid); err != nil {
			return ids{}, fmt.Errorf("the user %s has no number for an id", o.User)
		}
	}
	gid, err := strconv.Atoi(o.Group)
	if err != nil {
		g, lookupErr := user.LookupGroup(o.Group)
		if lookupErr != nil {
			return ids{}, fmt.Errorf("no group %s here: %w", o.Group, lookupErr)
		}
		if gid, err = strconv.Atoi(g.Gid); err != nil {
			return ids{}, fmt.Errorf("the group %s has no number for an id", o.Group)
		}
	}
	return ids{uid: uid, gid: gid, set: true}, nil
}

// parts are a placed path's names, each a plain name: never empty, "." or "..".
func parts(path string) ([]string, error) {
	names := strings.Split(path, "/")
	for _, name := range names {
		if name == "" || name == "." || name == ".." || strings.Contains(name, `\`) {
			return nil, fmt.Errorf("%q is no path below a folder", path)
		}
	}
	return names, nil
}

// holds checks a folder held open: its owner's, or, on the way to the one placed, an administrator's that no one else
// may change; one it made just now is given to its owner while it is still empty. Windows says no owner here: its
// rights come from the folder above.
func holds(root *os.Root, o ids, made, last bool, shown string) error {
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	uid, known := ownerOf(info)
	if !o.set || !known || uid == o.uid {
		return nil
	}
	if made && uid == 0 && empty(root) {
		return root.Chown(".", o.uid, o.gid)
	}
	if !last && uid == 0 && info.Mode().Perm()&0o022 == 0 {
		return nil
	}
	return fmt.Errorf("%s isn't its owner's (it is user %d's, not %d's): nothing is written there as an administrator",
		shown, uid, o.uid)
}

func empty(root *os.Root) bool {
	dir, err := root.Open(".")
	if err != nil {
		return false
	}
	defer func() { _ = dir.Close() }()
	_, err = dir.Readdirnames(1)
	return errors.Is(err, io.EOF)
}

// openFolders opens under, then each of names below it, making each that is missing, its owner's and private (0700);
// the last is its owner's and made private if it was there. It returns the last, held open.
func openFolders(under string, names []string, o ids) (*os.Root, error) {
	root, err := os.OpenRoot(under)
	if err != nil {
		return nil, err
	}
	shown := under
	if err := holds(root, o, false, len(names) == 0, shown); err != nil {
		_ = root.Close()
		return nil, err
	}
	for i, name := range names {
		shown += "/" + name
		made := root.Mkdir(name, placedFolderMode) == nil
		info, err := root.Lstat(name)
		if err != nil || !info.IsDir() {
			_ = root.Close()
			return nil, fmt.Errorf("%s isn't a folder (a link, or a file): nothing is written there", shown)
		}
		next, err := root.OpenRoot(name)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		root = next
		last := i == len(names)-1
		if err := holds(root, o, made, last, shown); err != nil {
			_ = root.Close()
			return nil, err
		}
		if last && o.set {
			if err := root.Chmod(".", placedFolderMode); err != nil {
				_ = root.Close()
				return nil, err
			}
		}
	}
	return root, nil
}

// placeFolder makes a placed folder, and the folders above it below Under.
func placeFolder(p Placed) error {
	o, err := lookup(p.Owner)
	if err != nil {
		return err
	}
	names, err := parts(p.Path)
	if err != nil {
		return err
	}
	root, err := openFolders(p.Under, names, o)
	if err != nil {
		return err
	}
	return root.Close()
}

// placeFile writes a placed file whole, its owner's alone (0600), and its folders below Under as they are missing.
func placeFile(p Placed, data []byte) error {
	o, err := lookup(p.Owner)
	if err != nil {
		return err
	}
	names, err := parts(p.Path)
	if err != nil {
		return err
	}
	root, err := openFolders(p.Under, names[:len(names)-1], o)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := names[len(names)-1]
	return writeIn(root, name, data, o, placedFileMode)
}

// placedCredential reads only the installed regular file in the held account folder. A reinstall can
// preserve a browser's authorization when the owner's credential still matches the service's hash.
func placedCredential(p Placed) string {
	o, err := lookup(p.Owner)
	if err != nil {
		return ""
	}
	names, err := parts(p.Path)
	if err != nil {
		return ""
	}
	root, err := openFolders(p.Under, names[:len(names)-1], o)
	if err != nil {
		return ""
	}
	defer func() { _ = root.Close() }()
	name := names[len(names)-1]
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return ""
	}
	file, err := root.OpenFile(name, os.O_RDONLY|credentialFlags, 0)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	const maxBytes = 128
	if err != nil || !os.SameFile(before, info) || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return ""
	}
	if uid, known := ownerOf(info); known && (info.Mode().Perm()&0077 != 0 || (o.set && uid != o.uid)) {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return ""
	}
	return strings.TrimSuffix(string(data), "\n")
}

// writeIn writes a file whole in a folder held open: new under a random name, given its owner and mode while it is
// open, then renamed over name, which replaces a link there rather than follows it.
func writeIn(root *os.Root, name string, data []byte, o ids, mode os.FileMode) error {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	temp := "." + name + "." + hex.EncodeToString(random)
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(temp) }() // gone once renamed; else what is left of it
	err = writeHeld(file, data, o, mode)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return root.Rename(temp, name)
}

// writeHeld writes an open file and gives it its owner and mode on itself.
func writeHeld(file *os.File, data []byte, o ids, mode os.FileMode) error {
	if _, err := file.Write(data); err != nil {
		return err
	}
	if o.set {
		if err := file.Chown(o.uid, o.gid); err != nil {
			return err
		}
	}
	if err := file.Chmod(mode); err != nil {
		return err
	}
	return file.Sync()
}

// Shared is Skalet's program in its own folder, both the owner's: they can replace the program as Skalet
// updates, with no administrator, while Skalet's own user reads and runs it and changes nothing (0755). Its folder is
// in an administrator's folder (Under), opened as it is and held, so no one swaps it on the way; it and the program are
// given their owner on themselves, never by path, whoever had them before.
type Shared struct {
	Under string // the folder that holds the program's folder: an administrator's that no one else changes
	Name  string // the program's folder's name in it
	File  string // the program's name in its folder
	From  string // the program to copy there; "" keeps the one there, given to the owner
	Owner Owner
}

// placeShared places the program's folder and the program, the owner's, from Under as it is.
func placeShared(s Shared) error {
	o, err := lookup(s.Owner)
	if err != nil {
		return err
	}
	for _, name := range []string{s.Name, s.File} {
		if names, err := parts(name); err != nil || len(names) != 1 {
			return fmt.Errorf("%q is no name of a file in a folder", name)
		}
	}
	under, err := os.OpenRoot(s.Under)
	if err != nil {
		return err
	}
	defer func() { _ = under.Close() }()
	if err := holds(under, o, false, false, s.Under); err != nil {
		return err
	}
	_ = under.Mkdir(s.Name, sharedMode)
	shown := join(s.Under, s.Name)
	if info, err := under.Lstat(s.Name); err != nil || !info.IsDir() {
		return fmt.Errorf("%s isn't a folder (a link, or a file): Skalet's program isn't placed there", shown)
	}
	folder, err := under.OpenRoot(s.Name)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	if o.set {
		if err := folder.Chown(".", o.uid, o.gid); err != nil {
			return err
		}
	}
	if err := folder.Chmod(".", sharedMode); err != nil {
		return err
	}
	if s.From == "" {
		if info, err := folder.Lstat(s.File); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%s isn't Skalet's program (a link, or nothing): it isn't given to its owner",
				join(shown, s.File))
		}
		if o.set {
			if err := folder.Lchown(s.File, o.uid, o.gid); err != nil {
				return err
			}
		}
		return folder.Chmod(s.File, sharedMode)
	}
	data, err := os.ReadFile(s.From) // #nosec G304 -- this skalet, which install copies
	if err != nil {
		return err
	}
	return writeIn(folder, s.File, data, o, sharedMode)
}

// discard removes a placed file: its folders opened from Under, and the file itself, a link there taken away as a
// link.
func discard(p Placed) error {
	names, err := parts(p.Path)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(p.Under)
	if err != nil {
		return err
	}
	for _, name := range names[:len(names)-1] {
		next, err := root.OpenRoot(name)
		_ = root.Close()
		if err != nil {
			return err
		}
		root = next
	}
	defer func() { _ = root.Close() }()
	return root.Remove(names[len(names)-1])
}
