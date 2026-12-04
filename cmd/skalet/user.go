package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/server"
)

// currentUser is this process's user: its name (without a Windows computer's or domain's), its uid and its gid.
var currentUser = func() (name, uid, gid string, err error) {
	u, err := user.Current()
	if err != nil {
		return "", "", "", err
	}
	name = u.Username
	if at := strings.LastIndex(name, `\`); at >= 0 {
		name = name[at+1:]
	}
	return name, u.Uid, u.Gid, nil
}

// asMeLine is what Skalet says, and logs, at every start as the person rather than as its own user.
func asMeLine(name string) string {
	return "running as " + name + ", not Skalet's own user: the owner's choice"
}

// ownUser decides who this serve runs as. As Skalet's own user, every owner surface asks for the owner's token, whose
// hash skalet system install left (o.Owner). As anyone else only by the person's choice, --as-me or SKALET_AS_ME=1,
// said and logged at every start; without that choice, a refusal that says how to set Skalet's own user up.
func ownUser(o *server.Options, asMe bool, stderr io.Writer) error {
	name, uid, _, err := currentUser()
	if err != nil {
		return fmt.Errorf("who runs Skalet isn't known: %w", err)
	}
	l := systemLayout()
	if strings.EqualFold(name, l.User) {
		gate, err := owner.LoadGate(l.OwnerHash)
		if err != nil {
			return fmt.Errorf("this is Skalet's own user, %s, and the owner's token's hash isn't at %s: run skalet "+
				"system install again, from the owner's account", l.User, l.OwnerHash)
		}
		home, err := serviceHome(l, uid)
		if err != nil {
			return err
		}
		o.TaskHome = home
		o.Owner = gate
		return nil
	}
	if !asMe {
		install := "sudo skalet system install"
		if runtime.GOOS == "windows" {
			install = "skalet system install, from a terminal run as administrator"
		}
		return fmt.Errorf("won't run as %s: Skalet runs as its own user, %s, which %s sets up. To run it as you "+
			"instead, choose so: skalet serve --as-me, or SKALET_AS_ME=1, which Skalet logs at every start", name, l.User,
			install)
	}
	line := asMeLine(name)
	_, _ = fmt.Fprintln(stderr, "skalet:", line)
	if err := logLine(o.Data, line); err != nil {
		_, _ = fmt.Fprintln(stderr, "skalet: Skalet's own log wasn't written:", err)
	}
	return nil
}

// skaletLog is Skalet's own log, in the data folder's logs/.
const skaletLog = "skalet.log"

// logLine adds a line, with its time, to Skalet's own log.
func logLine(dataFlag, line string) error {
	dir, err := paths.DataDir(dataFlag)
	if err != nil {
		return err
	}
	logs := paths.Data(dir).Logs()
	if err := paths.Folder(logs); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(logs, skaletLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // #nosec G304 -- Skalet's own log, in its data folder
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(file, "%s %s\n", time.Now().UTC().Format(time.RFC3339), line)
	return errors.Join(err, file.Close())
}

// asMeAsked is whether the person chose to run Skalet as themselves: --as-me, or SKALET_AS_ME=1.
func asMeAsked(flag bool) bool { return flag || os.Getenv("SKALET_AS_ME") == "1" }

// ownerToken is the owner's token in this person's account folder, which their skalet command and skalet mcp send to
// Skalet's service; "" when there is none.
var ownerToken = func() string {
	account, err := paths.AccountDir()
	if err != nil {
		return ""
	}
	return owner.ReadToken(account)
}

// homeOf reads the OS account record. On macOS the pinned Go toolchain queries Directory Services through libSystem.
func homeOf(name string) (string, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return "", err
	}
	return u.HomeDir, nil
}

func idsOf(name string) (uid, gid string, err error) {
	u, err := user.Lookup(name)
	if err != nil {
		return "", "", err
	}
	return u.Uid, u.Gid, nil
}

// nameOf is a user's login name by uid: who pkexec ran skalet system for (PKEXEC_UID).
func nameOf(uid string) (string, error) {
	u, err := user.LookupId(uid)
	if err != nil {
		return "", err
	}
	return u.Username, nil
}
