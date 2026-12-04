package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"skalet.app/skalet/internal/owner"
)

// commandTime is how long one of the system's programs may take: making a user or starting a service takes seconds,
// and a program that hangs past this has stopped answering.
const commandTime = 2 * time.Minute

// InstallPlan is install's plan for l's system, from what s says is there.
func InstallPlan(l Layout, s State) (Plan, error) {
	if s.PersonProblem != "" {
		return Plan{}, errors.New(s.PersonProblem)
	}
	if s.Person.Account == "" {
		// Never an install without the owner's token: Skalet's service would refuse to start without its hash.
		return Plan{}, errors.New("who runs skalet system install isn't known, for the owner's token")
	}
	var p Plan
	var err error
	switch l.OS {
	case "darwin":
		p, err = darwinInstall(l, s)
	case "windows":
		p, err = windowsInstall(l, s)
	default:
		p, err = linuxInstall(l, s)
	}
	if err != nil {
		return Plan{}, err
	}
	for _, app := range s.Unreadable {
		p.Warnings = append(p.Warnings, "this Skalet can't read the installed app "+app+": it stops once this Skalet "+
			"starts, until a version made for this Skalet is installed or it is removed")
	}
	if s.AppsProblem != "" {
		p.Warnings = append(p.Warnings, "the installed apps couldn't be checked ("+s.AppsProblem+"): any this Skalet "+
			"can't read stops once it starts")
	}
	return p, nil
}

// UninstallPlan is uninstall's: what install made, taken away; Skalet's folders too with purge.
func UninstallPlan(l Layout, s State, purge bool) (Plan, error) {
	switch l.OS {
	case "darwin":
		return darwinUninstall(l, s, purge), nil
	case "windows":
		return windowsUninstall(l, s), nil
	default:
		return linuxUninstall(l, s, purge)
	}
}

// Lookups are the read-only ways Look learns what is there: run a program and keep what it says, whether a path
// exists, a file's text, and a user's or a group's id on Linux, where there is one of that name.
type Lookups struct {
	Run    func(command []string) (string, error)
	Exists func(path string) bool
	Read   func(path string) ([]byte, error)
	User   func(name string) (id string, ok bool)
	Group  func(name string) (id string, ok bool)
	// Person is who installs (FindPerson); nil where no one does.
	Person func() (Person, error)
}

// Look is what is there now: Skalet's user and group, their ids on macOS, Linux's programs, and the service.
func Look(l Layout, executable string, look Lookups) State {
	s := State{Executable: executable, Installed: look.Exists(l.Service)}
	if look.Read != nil {
		s.Made = readMade(look.Read(madePath(l)))
	}
	if look.Person != nil {
		if person, err := look.Person(); err != nil {
			s.PersonProblem = err.Error()
		} else {
			s.Person = person
		}
	}
	switch l.OS {
	case "darwin":
		s.UserID, s.UserExists = dsID(look.Run, "/Users/"+l.User, "UniqueID")
		s.GroupID, s.GroupExists = dsID(look.Run, "/Groups/"+l.Group, "PrimaryGroupID")
		if !s.UserExists && look.User != nil {
			if id, ok := look.User(l.User); ok {
				s.UserID, _ = strconv.Atoi(id)
				s.UserExists = true
			}
		}
		if !s.GroupExists && look.Group != nil {
			if id, ok := look.Group(l.Group); ok {
				s.GroupID, _ = strconv.Atoi(id)
				s.GroupExists = true
			}
		}
		s.UsedIDs = map[int]bool{}
		for _, list := range [][]string{{"/Users", "UniqueID"}, {"/Groups", "PrimaryGroupID"}} {
			out, err := look.Run([]string{macDscl, ".", "-list", list[0], list[1]})
			if err != nil {
				if !s.UserExists || !s.GroupExists {
					s.IdentityProblem = "cannot verify available macOS service account IDs in Directory Services"
				}
				continue
			}
			for line := range strings.SplitSeq(out, "\n") {
				fields := strings.Fields(line)
				if len(fields) == 2 {
					if id, err := strconv.Atoi(fields[1]); err == nil {
						s.UsedIDs[id] = true
					}
				}
			}
		}
	case "windows":
		_, err := look.Run([]string{l.System32 + `\net.exe`, "user", l.User})
		s.UserExists = err == nil
		_, err = look.Run([]string{l.System32 + `\schtasks.exe`, "/Query", "/TN", taskName})
		s.Installed = err == nil
	default:
		var uid, gid string
		uid, s.UserExists = look.User(l.User)
		gid, s.GroupExists = look.Group(l.Group)
		s.UserID, _ = strconv.Atoi(uid)
		s.GroupID, _ = strconv.Atoi(gid)
		s.Programs = map[string]bool{}
		for _, candidates := range linuxPrograms {
			for _, path := range candidates {
				s.Programs[path] = look.Exists(path)
			}
		}
	}
	return s
}

// dsID is a Directory Services record's id attribute, and whether the record is there.
func dsID(run func([]string) (string, error), record, attribute string) (int, bool) {
	out, err := run([]string{macDscl, ".", "-read", record, attribute})
	if err != nil {
		return 0, false
	}
	for line := range strings.SplitSeq(out, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), attribute+":"); ok {
			id, _ := strconv.Atoi(strings.TrimSpace(value))
			return id, true
		}
	}
	return 0, true
}

// Machine is the Host that changes this computer: its programs run as they are, its files written whole.
type Machine struct{}

// Run runs a fixed program by absolute path with its arguments as a list, never a shell.
func (Machine) Run(command []string) (string, error) {
	if len(command) == 0 || !absolute(command[0]) {
		return "", errors.New("a program is run only by its absolute path")
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandTime)
	defer cancel()
	// The program is one of the system's own, by the absolute path a plan names; its arguments are Skalet's.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- the system's own programs, by the absolute paths in this package
	out, err := exec.CommandContext(ctx, command[0], command[1:]...).CombinedOutput() // #nosec G204 -- the system's own programs, by absolute path
	return string(out), err
}

// Write writes a file whole: to a temporary file beside it, then renamed over it, with its mode.
func (Machine) Write(w Write) error {
	data := w.Data
	if w.From != "" {
		read, err := os.ReadFile(w.From) // #nosec G304 -- this skalet, which install copies
		if err != nil {
			return err
		}
		data = read
	}
	if w.UTF16 {
		data = utf16File(data)
	}
	return writeWhole(w.Path, data, w.Mode)
}

// MakeDir makes a folder with the system's default rights, which Windows' folders pass on.
func (Machine) MakeDir(path string) error { return os.MkdirAll(path, 0o750) }

// Remove removes one of Skalet's own paths, with everything in it, and nothing else.
func (Machine) Remove(path string) error {
	if !absolute(path) || !strings.Contains(strings.ToLower(path), "skalet") {
		return fmt.Errorf("%s is not one of Skalet's own paths", path)
	}
	return os.RemoveAll(path)
}

// Password is a new random password for a step that makes a Windows user.
func (Machine) Password() (string, error) { return newPassword() }

// OwnerToken makes the owner's token and places it in the person's file, and only its SHA-256 in Skalet's, each its
// owner's as it is written (place.go).
func (Machine) OwnerToken(t OwnerToken) error {
	if existing := placedCredential(t.Token); len(existing) == 43 && owner.HashOf(existing) == placedCredential(t.Hash) {
		return nil
	}
	token, hash, err := owner.NewToken()
	if err != nil {
		return err
	}
	if err := placeFile(t.Token, []byte(token+"\n")); err != nil {
		return err
	}
	return placeFile(t.Hash, []byte(hash+"\n"))
}

// Folder places a folder below one another account controls (place.go).
func (Machine) Folder(p Placed) error { return placeFolder(p) }

// Discard takes a placed file away, from the folder that holds it (place.go).
func (Machine) Discard(p Placed) error { return discard(p) }

// Shared places Skalet's program and its folder, the owner's (place.go).
func (Machine) Shared(s Shared) error { return placeShared(s) }

// absolute is whether path is absolute on Unix or on Windows, whichever system the plan is for.
func absolute(path string) bool {
	return strings.HasPrefix(path, "/") || (len(path) > 2 && path[1] == ':' && path[2] == '\\')
}

// KeepLog keeps what an install or uninstall said, whole, at Layout.SetupLog, where the owner can read why a setup
// failed: readable by anyone (0644), as no step prints a secret. Its folder is made where it is missing; one that is a
// link is refused, as an administrator writes there.
func KeepLog(l Layout, said []byte) error {
	folder := dir(l.SetupLog)
	if err := os.MkdirAll(folder, 0o755); err != nil { // #nosec G301 -- Skalet's folder or /var/log, which anyone reads
		return err
	}
	if info, err := os.Lstat(folder); err != nil || !info.IsDir() {
		return fmt.Errorf("%s isn't a folder (a link, or a file): the setup log isn't kept there", folder)
	}
	return writeWhole(l.SetupLog, said, 0o644)
}

// WriteShared writes a file anyone on the computer may read (0644), whole: the launcher's address, with no secret.
func WriteShared(path string, data []byte) error { return writeWhole(path, data, 0o644) }

func writeWhole(path string, data []byte, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }() // #nosec G703 -- the temporary file this function made
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path) // #nosec G703 -- a path of Skalet's layout, or the one --announce names
}
