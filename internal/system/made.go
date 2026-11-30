package system

import (
	"encoding/json"
	"fmt"
	"os/user"
	"strconv"
)

// Install makes Skalet's user and group only where there are none of their names, and keeps a record of what it made
// (Made), beside Skalet's program, where only an administrator writes. An account of the same name that install
// didn't make, a person's or another service's, is never taken over: install refuses, and says how to go on. Uninstall
// removes only the user and group the record names, with the ids they have now, and leaves any other with a note.

// madeFile is the record's name, in the folder of Skalet's program.
const madeFile = "own-user.json"

// madeBytes bounds the record read: four short fields.
const madeBytes = 4096

// Made is Skalet's record of the user and group install made: their names, and their ids once they have them (none
// on Windows, whose net user says none; there the name the record holds says it).
type Made struct {
	User  string `json:"user"`
	UID   string `json:"uid,omitempty"`
	Group string `json:"group,omitempty"`
	GID   string `json:"gid,omitempty"`
}

// Record is the step that writes the record. Lookup fills its ids as the step runs, from the accounts the steps
// before it made (Linux, whose useradd chooses them).
type Record struct {
	Path   string
	Made   Made
	Lookup bool
}

// madePath is where the record is: beside Skalet's program.
func madePath(l Layout) string { return join(dir(l.Program), madeFile) }

// readMade is the record, or nil where there is none to read.
func readMade(data []byte, err error) *Made {
	if err != nil || len(data) > madeBytes {
		return nil
	}
	var m Made
	if json.Unmarshal(data, &m) != nil || m.User == "" {
		return nil
	}
	return &m
}

// account is how the record knows one account of Skalet's name that is here.
type account struct {
	kind, name string
	recorded   string // the name the record holds for it
	recordedID string // the id it holds, "" before the account had one
	id         int    // its id now: 0 where the system says none (Windows; a macOS record without its id yet)
	windows    bool
}

// made is whether the record names the account, and whether with the id it has now.
func (a account) made() (named, same bool) {
	if a.recorded == "" || a.recorded != a.name {
		return false, false
	}
	return true, a.windows || a.recordedID == strconv.Itoa(a.id)
}

// takeable is whether install may set the account up as Skalet's: the one it made, or one its record names that an
// install stopped part way made, before it had an id to record (or, on macOS, before its record had its id).
func (a account) takeable() bool {
	named, same := a.made()
	return named && (same || a.recordedID == "" || a.id == 0)
}

// accounts are the user and the group of Skalet's name, as the record and the system know them.
func accounts(l Layout, s State) (user, group account) {
	m := s.Made
	if m == nil {
		m = &Made{}
	}
	windows := l.OS == "windows"
	return account{kind: "user", name: l.User, recorded: m.User, recordedID: m.UID, id: s.UserID, windows: windows},
		account{kind: "group", name: l.Group, recorded: m.Group, recordedID: m.GID, id: s.GroupID, windows: windows}
}

// refuseTakeover is why install won't go on: an account of Skalet's name is here that it didn't make.
func refuseTakeover(l Layout, s State) error {
	u, g := accounts(l, s)
	for _, a := range []struct {
		account
		exists bool
		remove string
	}{{u, s.UserExists, removeUser(l)}, {g, s.GroupExists && l.OS != "windows", removeGroup(l)}} {
		if a.exists && !a.takeable() {
			return fmt.Errorf("there is a %s named %s here, and skalet system install didn't make it (%s doesn't "+
				"name it with its id): Skalet won't take it over. If nothing uses it, remove it (%s), then install again",
				a.kind, a.name, madePath(l), a.remove)
		}
	}
	return nil
}

// removable says which of the user and group uninstall removes: those the record names with the ids they have now.
// Each it leaves gets a note.
func removable(l Layout, s State) (user, group bool, notes []string) {
	u, g := accounts(l, s)
	_, user = u.made()
	_, group = g.made()
	for _, a := range []struct {
		account
		exists, removed bool
	}{{u, s.UserExists, user}, {g, s.GroupExists && l.OS != "windows", group}} {
		if a.exists && !a.removed {
			notes = append(notes, fmt.Sprintf("The %s %s stays: skalet system install didn't make it (%s doesn't name "+
				"it with its id), so uninstall leaves it.", a.kind, a.name, madePath(l)))
		}
	}
	return user, group, notes
}

func removeUser(l Layout) string {
	switch l.OS {
	case "darwin":
		return "sudo dscl . -delete /Users/" + l.User
	case "windows":
		return "net user " + l.User + " /delete"
	default:
		return "sudo userdel " + l.User
	}
}

func removeGroup(l Layout) string {
	if l.OS == "darwin" {
		return "sudo dscl . -delete /Groups/" + l.Group
	}
	return "sudo groupdel " + l.Group
}

// recordStep writes the record: before install makes anything, with the ids where they are known.
func recordStep(l Layout, m Made, lookup bool) Step {
	what := "Keep Skalet's record of the user and group it makes, where only an administrator writes"
	if lookup {
		what = "Keep their ids in Skalet's record, so uninstall removes these and no others"
	}
	return Step{What: what, Record: &Record{Path: madePath(l), Made: m, Lookup: lookup}}
}

// Record writes Skalet's record of its user and group, its ids looked up first where the step asks.
func (Machine) Record(r Record) error {
	m := r.Made
	if r.Lookup {
		if u, err := user.Lookup(m.User); err == nil {
			m.UID = u.Uid
		}
		if g, err := user.LookupGroup(m.Group); err == nil {
			m.GID = g.Gid
		}
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeWhole(r.Path, append(data, '\n'), 0o644)
}
