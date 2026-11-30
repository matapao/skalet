package system

import (
	"strings"
	"testing"
)

// hasCommand is whether a plan runs a command that contains part.
func hasCommand(p Plan, part string) bool {
	for _, c := range commands(p) {
		if strings.Contains(strings.Join(c, " "), part) {
			return true
		}
	}
	return false
}

// stateOn is a computer of goos where an account of Skalet's name is there, or not, with the ids given.
func stateOn(goos string, user, group bool, uid, gid int, made *Made) State {
	s := State{Executable: "/elsewhere/skalet", Person: me[goos], UsedIDs: map[int]bool{}, UserExists: user,
		GroupExists: group, UserID: uid, GroupID: gid, Made: made}
	if goos == "linux" {
		s = linuxHere(s)
	}
	return s
}

// An account of Skalet's name that install didn't make, a person's or another service's, is never taken over: install
// refuses, and says how to go on, on every system.
func TestInstallNeverTakesOverAnAccountItDidntMake(t *testing.T) {
	for goos, remove := range map[string]string{
		"linux": "sudo userdel skalet", "darwin": "sudo dscl . -delete /Users/_skalet", "windows": "net user skalet /delete",
	} {
		l := layout(goos)
		for name, s := range map[string]State{
			"no record":           stateOn(goos, true, true, 990, 989, nil),
			"another user's name": stateOn(goos, true, true, 990, 989, &Made{User: "someone", UID: "990"}),
		} {
			_, err := InstallPlan(l, s)
			if err == nil || !strings.Contains(err.Error(), "didn't make it") || !strings.Contains(err.Error(), remove) ||
				!strings.Contains(err.Error(), madePath(l)) {
				t.Errorf("%s, %s: %v", goos, name, err)
			}
		}
		if goos == "windows" {
			continue // net user says no id: there the record's name says it
		}
		// The record names it, but its id is another now: it was removed, and another account took the name.
		_, err := InstallPlan(l, stateOn(goos, true, true, 991, 989,
			&Made{User: l.User, UID: "990", Group: l.Group, GID: "989"}))
		if err == nil || !strings.Contains(err.Error(), "user named "+l.User) {
			t.Errorf("%s, another id: %v", goos, err)
		}
		// A group of Skalet's name that install didn't make, with no user: refused too.
		_, err = InstallPlan(l, stateOn(goos, false, true, 0, 20, nil))
		if err == nil || !strings.Contains(err.Error(), "group named "+l.Group) {
			t.Errorf("%s, a group: %v", goos, err)
		}
	}
}

// Install sets up what it made again, and takes what an install that stopped part way made: an account its record
// names before it had an id to record.
func TestInstallTakesWhatItMade(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		l := layout(goos)
		for name, s := range map[string]State{
			"its own":           stateOn(goos, true, true, 990, 989, &Made{User: l.User, UID: "990", Group: l.Group, GID: "989"}),
			"one without an id": stateOn(goos, true, true, 990, 989, &Made{User: l.User, Group: l.Group}),
		} {
			if _, err := InstallPlan(l, s); err != nil {
				t.Errorf("%s, %s: %v", goos, name, err)
			}
		}
	}
	// On macOS, the record is written with the ids before the user is made; one whose record was refused part way
	// has no UniqueID yet.
	l := layout("darwin")
	if _, err := InstallPlan(l, stateOn("darwin", true, false, 0, 0, &Made{User: l.User, UID: "450"})); err != nil {
		t.Errorf("macOS, a user made part way: %v", err)
	}
}

// Uninstall removes only the user and group its record names with the ids they have now, and says why it leaves any
// other.
func TestUninstallRemovesOnlyTheAccountsInstallMade(t *testing.T) {
	removes := map[string][2]string{
		"linux":   {"userdel skalet", "groupdel skalet"},
		"darwin":  {"-delete /Users/_skalet", "-delete /Groups/_skalet"},
		"windows": {"user skalet /delete", ""},
	}
	for goos, remove := range removes {
		l := layout(goos)
		mine := &Made{User: l.User, UID: "990", Group: l.Group, GID: "989"}
		p, err := UninstallPlan(l, stateOn(goos, true, true, 990, 989, mine), false)
		if err != nil || !hasCommand(p, remove[0]) || (remove[1] != "" && !hasCommand(p, remove[1])) {
			t.Errorf("%s, its own: %v %q", goos, err, commands(p))
		}
		for name, s := range map[string]State{
			"no record":     stateOn(goos, true, true, 990, 989, nil),
			"another's ids": stateOn(goos, true, true, 991, 988, mine),
			"no id yet":     stateOn(goos, true, true, 990, 989, &Made{User: l.User, Group: l.Group}),
		} {
			if goos == "windows" && name != "no record" {
				continue // net user says no id: there the record's name says it
			}
			p, err := UninstallPlan(l, s, false)
			if err != nil || hasCommand(p, remove[0]) || (remove[1] != "" && hasCommand(p, remove[1])) {
				t.Errorf("%s, %s: removed an account install didn't make: %v %q", goos, name, err, commands(p))
			}
			if len(p.Notes) == 0 || !strings.Contains(p.Notes[0], "didn't make it") {
				t.Errorf("%s, %s: no note of the account it left: %q", goos, name, p.Notes)
			}
		}
	}
}
