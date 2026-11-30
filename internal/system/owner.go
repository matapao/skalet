package system

import (
	"errors"
	"fmt"
	"strings"

	"skalet.app/skalet/internal/owner"
)

// Person is who runs skalet system install: the person whose account folder gets the owner's token, which their
// desktop app, their skalet command and their skalet mcp send to Skalet's service (internal/owner).
type Person struct {
	Name string
	// UID and GID own the token and its folder on Unix; empty on Windows, where the installing person writes their own.
	UID, GID string
	// Home is the folder the account folder is placed from (their home; LOCALAPPDATA on Windows), and Account their
	// account folder in it, as internal/paths finds it for them.
	Home, Account string
}

// Token is the owner's token file in the person's account folder.
func (p Person) Token() string { return join(p.Account, owner.TokenFile) }

// placed is a file in the person's account folder, or the folder itself (""), placed from their home.
func (p Person) placed(name string) Placed {
	path := strings.ReplaceAll(strings.Trim(strings.TrimPrefix(p.Account, p.Home), `/\`), `\`, "/")
	if name != "" {
		path += "/" + name
	}
	return Placed{Under: p.Home, Path: path, Owner: Owner{User: p.UID, Group: p.GID}}
}

// OwnerToken is the step that makes the owner's token: written to the person's file, and only its SHA-256 to Skalet's.
// The token itself is printed nowhere.
type OwnerToken struct {
	Token Placed // the person's file (0600)
	Hash  Placed // Skalet's file (0600 on Unix; on Windows in Skalet's folder, where a hash says nothing of the token)
}

// ownerHash is the token's hash as Skalet's own user gets it: placed from the folder that holds its account folder,
// its home on Linux and Skalet's folder elsewhere.
func ownerHash(l Layout, skalet Owner) Placed {
	under := l.Base
	if l.OS == "linux" {
		under = l.Home
	}
	path := strings.ReplaceAll(strings.Trim(strings.TrimPrefix(l.OwnerHash, under), `/\`), `\`, "/")
	if l.OS == "windows" {
		skalet = Owner{}
	}
	return Placed{Under: under, Path: path, Owner: skalet}
}

// Asked is who install or uninstall was told the owner is: --owner, by login name, and on Windows --owner-local, that
// person's LOCALAPPDATA. The desktop app says both, so the token goes to the person who asked for Skalet, whoever
// typed an administrator's password for it: macOS's Installer runs its script as root, and Windows' elevation may be
// another account's.
type Asked struct{ Name, Local string }

// Accounts are how FindPerson knows a person: their ids and their home by name, their name by uid, and this
// process's own user.
type Accounts struct {
	IDs     func(name string) (uid, gid string, err error)
	Name    func(uid string) (string, error)
	Home    func(name string) (string, error)
	Current func() (name, uid, gid string, err error)
}

// nameChars bounds a login name: macOS's and Linux's are 32 at most, and a Windows account with its domain fits too.
const nameChars = 104

// loginName is whether a login name can be the owner's: no path, no option, nothing a system's tools read apart.
func loginName(goos, name string) bool {
	if name == "" || len(name) > nameChars || name[0] == '-' || name[0] == '.' {
		return false
	}
	for _, r := range name {
		ok := r == '.' || r == '_' || r == '-' || ('0' <= r && r <= '9') || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z')
		if goos == "windows" {
			ok = ok || r == ' ' || r == '\\' || r > 127
		}
		if !ok {
			return false
		}
	}
	return true
}

// FindPerson is who installs, for the owner's token. On Unix: the person --owner names; else the one sudo ran it for
// (SUDO_USER, SUDO_UID, SUDO_GID); else the one pkexec ran it for (PKEXEC_UID, by uid); else this process's own user;
// never root. On Windows: --owner and --owner-local together, else this process's user, whose LOCALAPPDATA holds
// their account folder.
func FindPerson(goos string, asked Asked, env func(string) string, a Accounts) (Person, error) {
	if goos == "windows" {
		return windowsPerson(asked, env)
	}
	if asked.Local != "" {
		return Person{}, errors.New("--owner-local is for Windows, where it names the owner's LOCALAPPDATA")
	}
	name, uid, gid, err := unixPerson(asked, env, a)
	if err != nil {
		return Person{}, err
	}
	if uid == "0" {
		return Person{}, errors.New("skalet system install gives the owner's token to a person, never to root: run " +
			"it with sudo from your own account, or name the owner with --owner")
	}
	folder, err := a.Home(name)
	if err != nil || folder == "" {
		return Person{}, errors.New("the home folder of " + name + " isn't known, for the owner's token")
	}
	account := folder + "/.config/" + shownName
	if goos == "darwin" {
		account = folder + "/Library/Application Support/" + shownName
	}
	return Person{Name: name, UID: uid, GID: gid, Home: folder, Account: account}, nil
}

// unixPerson is the owner's name and ids on Unix, in FindPerson's order.
func unixPerson(asked Asked, env func(string) string, a Accounts) (name, uid, gid string, err error) {
	if asked.Name != "" {
		if !loginName("unix", asked.Name) {
			return "", "", "", fmt.Errorf("--owner %q isn't a login name", asked.Name)
		}
		if uid, gid, err = a.IDs(asked.Name); err != nil {
			return "", "", "", fmt.Errorf("--owner %s: no such user here", asked.Name)
		}
		return asked.Name, uid, gid, nil
	}
	if name, uid, gid = env("SUDO_USER"), env("SUDO_UID"), env("SUDO_GID"); name != "" && uid != "" && gid != "" {
		return name, uid, gid, nil
	}
	if uid = env("PKEXEC_UID"); uid != "" {
		if name, err = a.Name(uid); err != nil {
			return "", "", "", fmt.Errorf("pkexec ran this for user %s, who isn't known here", uid)
		}
		if _, gid, err = a.IDs(name); err != nil {
			return "", "", "", fmt.Errorf("pkexec ran this for %s, whose group isn't known here", name)
		}
		return name, uid, gid, nil
	}
	return a.Current()
}

// windowsPerson is the owner on Windows: --owner with --owner-local, else this process's user.
func windowsPerson(asked Asked, env func(string) string) (Person, error) {
	name, local := asked.Name, asked.Local
	if name != "" || local != "" {
		if name == "" || local == "" {
			return Person{}, errors.New("--owner and --owner-local go together on Windows: the owner's name and their " +
				"LOCALAPPDATA")
		}
		if !loginName("windows", name) {
			return Person{}, fmt.Errorf("--owner %q isn't a login name", name)
		}
		if !absolute(local) || strings.HasPrefix(local, "/") {
			return Person{}, fmt.Errorf("--owner-local %s isn't an absolute folder", local)
		}
	} else {
		name, local = env("USERNAME"), env("LOCALAPPDATA")
		if local == "" {
			return Person{}, errors.New("LOCALAPPDATA isn't set: run skalet system install from your own account's " +
				"terminal, run as administrator")
		}
	}
	local = strings.TrimRight(local, `\`)
	return Person{Name: name, Home: local, Account: winJoin(local, shownName)}, nil
}

// ownerSteps make the owner's token before Skalet's service first starts, as it runs only with the token's hash there:
// the person's file placed from their home, Skalet's from its own folder, each given its owner as it is written,
// never by a path either could change on the way. skalet is Skalet's own user, as the step runs.
func ownerSteps(l Layout, p Person, skalet Owner) []Step {
	what := "Make the owner's token: " + p.Name + "'s alone, in their account folder (0600), and only its SHA-256 for " +
		"Skalet, so Skalet knows " + p.Name + " from anyone else on this computer"
	folder := p.placed("")
	return []Step{
		{What: "Make " + p.Name + "'s account folder, theirs alone (0700)", Folder: &folder},
		{What: what, Owner: &OwnerToken{Token: p.placed(owner.TokenFile), Hash: ownerHash(l, skalet)}},
	}
}

// ownerRemoval takes the token and its hash away, as uninstall does, each from the folder that holds it.
func ownerRemoval(l Layout, p Person) []Step {
	hash := ownerHash(l, Owner{})
	steps := []Step{{What: "Remove the owner's token's hash", Discard: &hash, MayFail: true}}
	if p.Account != "" {
		token := p.placed(owner.TokenFile)
		steps = append(steps, Step{What: "Remove " + p.Name + "'s owner's token", Discard: &token, MayFail: true})
	}
	return steps
}

// join joins a folder and a file name with the folder's own separator.
func join(folder, name string) string {
	if strings.Contains(folder, `\`) && !strings.Contains(folder, "/") {
		return folder + `\` + name
	}
	return folder + "/" + name
}
