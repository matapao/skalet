package main

import (
	"fmt"
	"os/user"
	"runtime"
	"strings"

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

// ownUser has serve run only as Skalet's own user, where every owner surface asks for the owner's token, whose hash
// skalet system install left (o.Owner); anyone else is refused, told how to set Skalet's own user up.
func ownUser(o *server.Options) error {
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
	install := "sudo skalet system install"
	if runtime.GOOS == "windows" {
		install = "skalet system install, from a terminal run as administrator"
	}
	return fmt.Errorf("won't run as %s: Skalet runs as its own user, %s, which %s sets up", name, l.User, install)
}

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
