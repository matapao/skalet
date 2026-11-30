package system

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Claim is a folder any user may have made before install (Windows' ProgramData lets them), made the administrators'
// alone before anything of Skalet's goes in it: whoever made it first could otherwise change what Skalet's service
// reads there, or point it elsewhere. System32 is where icacls is.
type Claim struct {
	Path     string
	System32 string
}

// Claim makes c's folder the administrators' alone, through icacls by absolute path (claim).
func (m Machine) Claim(c Claim) error { return claim(c, m.Run) }

// claim takes a folder over in an order that leaves no one a way back in. The folder itself first: made if missing,
// refused if it is a link (a junction would carry every later change elsewhere), then its owner Administrators and its
// rights reset to SYSTEM's and Administrators' in full and Users' to read, none inherited, so no one else adds to it from
// here on. Then what was in it: refused if anything there is a link, and each entry, with all below it, made the
// administrators' and given the folder's rights. icacls's /L acts on a link itself, never on where it points, should one
// appear in a folder its maker still holds while this runs.
func claim(c Claim, run func(command []string) (string, error)) error {
	if err := os.MkdirAll(c.Path, 0o750); err != nil {
		return err
	}
	if info, err := os.Lstat(c.Path); err != nil || !info.IsDir() {
		return fmt.Errorf("%s isn't a folder (a link, or a file): Skalet won't use it. Remove it, then install again",
			c.Path)
	}
	icacls := func(args ...string) error {
		command := append([]string{c.System32 + `\icacls.exe`}, args...)
		if out, err := run(command); err != nil {
			return fmt.Errorf("%s: %w%s", shown(command), err, said(out))
		}
		return nil
	}
	if err := icacls(c.Path, "/setowner", sidAdmins, "/C", "/Q"); err != nil {
		return err
	}
	if err := icacls(c.Path, "/reset", "/C", "/Q"); err != nil {
		return err
	}
	if err := icacls(c.Path, "/inheritance:r", "/grant:r", sidSystem+":(OI)(CI)F", sidAdmins+":(OI)(CI)F",
		sidUsers+":(OI)(CI)RX", "/C", "/Q"); err != nil {
		return err
	}
	if err := noLinks(c.Path); err != nil {
		return err
	}
	entries, err := os.ReadDir(c.Path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		inside := join(c.Path, entry.Name())
		if err := icacls(inside, "/setowner", sidAdmins, "/T", "/C", "/L", "/Q"); err != nil {
			return err
		}
		if err := icacls(inside, "/reset", "/T", "/C", "/L", "/Q"); err != nil {
			return err
		}
	}
	return nil
}

// errLink stops a walk at the first link.
var errLink = errors.New("a link")

// noLinks is why a folder can't be claimed: a link anywhere in it (a symbolic link, or on Windows a junction or another
// reparse point, which Go reports as irregular), found without following any.
func noLinks(folder string) error {
	found := ""
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			found = path
			return errLink
		}
		return nil
	})
	if errors.Is(err, errLink) {
		return fmt.Errorf("%s is a link: Skalet won't take over a folder someone else made with links in it. "+
			"Remove %s, then install again", found, folder)
	}
	return err
}
