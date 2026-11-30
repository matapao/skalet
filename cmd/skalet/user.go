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
	"skalet.app/skalet/internal/system"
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
	name, _, _, err := currentUser()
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

// skaletLog is Skalet's own log, beside its apps' logs in the data folder.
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

// ownerTokenCommand gives the owner's token in this person's account folder to the program that asked: Skalet's
// desktop app, over the person's own SSH, so its window reaches Skalet's service on that computer as its owner. The
// SSH connection is the person's way in, and the app sends the token only to a launcher that proves it holds its hash
// (internal/owner). Never to a terminal, where it would stay on the screen and in its scrollback.
func ownerTokenCommand(args []string, stdout io.Writer) error {
	if len(args) > 0 {
		return errors.New("skalet owner-token takes no argument; see skalet help")
	}
	if file, ok := stdout.(*os.File); ok {
		if info, err := file.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return errors.New("skalet owner-token gives the owner's token to a program (Skalet's desktop app, over " +
				"SSH), never to a terminal")
		}
	}
	token := ownerToken()
	if token == "" {
		return errors.New("this account holds no owner's token: skalet system install, run from this account, " +
			"leaves it here")
	}
	_, err := fmt.Fprintln(stdout, token)
	return err
}

// homeOf is a user's home folder by name: macOS's Directory Services says it, where Go's own lookup without cgo reads
// only /etc/passwd; elsewhere the system's user database.
func homeOf(name string) (string, error) {
	if runtime.GOOS == "darwin" {
		out, err := system.Machine{}.Run([]string{"/usr/bin/dscl", ".", "-read", "/Users/" + name, "NFSHomeDirectory"})
		if err != nil {
			return "", err
		}
		for line := range strings.SplitSeq(out, "\n") {
			if home, ok := strings.CutPrefix(strings.TrimSpace(line), "NFSHomeDirectory:"); ok {
				return strings.TrimSpace(home), nil
			}
		}
		return "", errors.New("no home folder of " + name + " in Directory Services")
	}
	u, err := user.Lookup(name)
	if err != nil {
		return "", err
	}
	return u.HomeDir, nil
}

// idsOf is a user's uid and gid by login name: macOS's Directory Services says them, as it says homes (homeOf);
// elsewhere the system's user database.
func idsOf(name string) (uid, gid string, err error) {
	if runtime.GOOS != "darwin" {
		u, err := user.Lookup(name)
		if err != nil {
			return "", "", err
		}
		return u.Uid, u.Gid, nil
	}
	out, err := system.Machine{}.Run([]string{"/usr/bin/dscl", ".", "-read", "/Users/" + name, "UniqueID",
		"PrimaryGroupID"})
	if err != nil {
		return "", "", err
	}
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if value, ok := strings.CutPrefix(line, "UniqueID:"); ok {
			uid = strings.TrimSpace(value)
		}
		if value, ok := strings.CutPrefix(line, "PrimaryGroupID:"); ok {
			gid = strings.TrimSpace(value)
		}
	}
	if uid == "" || gid == "" {
		return "", "", errors.New("no ids of " + name + " in Directory Services")
	}
	return uid, gid, nil
}

// nameOf is a user's login name by uid: who pkexec ran skalet system for (PKEXEC_UID).
func nameOf(uid string) (string, error) {
	u, err := user.LookupId(uid)
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// giveNode is serve's --node and --node-electron, which win over SKALET_NODE and SKALET_NODE_ELECTRON: the Node the
// engine and Node apps run on (apps.FindNode reads them). A service definition gives them, as Skalet's own user reaches
// no person's Node and launchd gives it no PATH to Homebrew's; without --node, the variables as they are.
func giveNode(program string, electron bool) error {
	if program == "" {
		if electron {
			return errors.New("--node-electron says the Node --node names is Electron: give --node too")
		}
		return nil
	}
	if err := os.Setenv("SKALET_NODE", program); err != nil {
		return err
	}
	if electron {
		return os.Setenv("SKALET_NODE_ELECTRON", "1")
	}
	return os.Unsetenv("SKALET_NODE_ELECTRON")
}
