package system

import (
	"errors"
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

// FindPerson is who runs install: on Unix the person sudo ran it for (SUDO_USER, SUDO_UID, SUDO_GID), else this
// process's own user, never root alone; on Windows this process's user, whose LOCALAPPDATA holds their account folder.
// home is a user's home folder by name.
func FindPerson(goos string, env func(string) string, home func(name string) (string, error),
	current func() (name, uid, gid string, err error)) (Person, error) {
	if goos == "windows" {
		local := env("LOCALAPPDATA")
		if local == "" {
			return Person{}, errors.New("LOCALAPPDATA isn't set: run skalet system install from your own account's " +
				"terminal, run as administrator")
		}
		local = strings.TrimRight(local, `\`)
		return Person{Name: env("USERNAME"), Home: local, Account: winJoin(local, shownName)}, nil
	}
	name, uid, gid := env("SUDO_USER"), env("SUDO_UID"), env("SUDO_GID")
	if name == "" || uid == "" || gid == "" {
		var err error
		if name, uid, gid, err = current(); err != nil {
			return Person{}, err
		}
	}
	if uid == "0" {
		return Person{}, errors.New("skalet system install gives the owner's token to the person who runs it: run it " +
			"with sudo from your own account, never as root alone")
	}
	folder, err := home(name)
	if err != nil || folder == "" {
		return Person{}, errors.New("the home folder of " + name + " isn't known, for the owner's token")
	}
	account := folder + "/.config/" + shownName
	if goos == "darwin" {
		account = folder + "/Library/Application Support/" + shownName
	}
	return Person{Name: name, UID: uid, GID: gid, Home: folder, Account: account}, nil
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
