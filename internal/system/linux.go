package system

import (
	"errors"
	"fmt"
	"strings"
)

// State is what install or uninstall finds before it plans: so a second install changes only what differs, and
// uninstall takes away only what is there.
type State struct {
	Executable  string // this skalet, which install copies
	UserExists  bool
	GroupExists bool
	// UserID and GroupID are the existing user's and group's ids (macOS and Linux), so a second install keeps them and
	// knows them from the record of what install made (Made).
	UserID, GroupID int
	// Made is Skalet's record of the user and group install made; nil where there is none.
	Made *Made
	// UsedIDs are the user and group ids macOS has given, from which a new one is chosen.
	UsedIDs         map[int]bool
	IdentityProblem string // macOS could not enumerate existing IDs before allocating a service account.
	// Programs are the candidate programs that exist here (Linux, whose distributions keep them apart).
	Programs  map[string]bool
	Installed bool // the service's unit, plist or task is there
	// Person is who installs, whose account folder gets the owner's token; PersonProblem says why there is none.
	Person        Person
	PersonProblem string
	// Unreadable are the installed apps this program can't read, each with why, and AppsProblem why they couldn't be
	// checked: install says so before it changes anything, as each stops once this Skalet starts.
	Unreadable  []string
	AppsProblem string
}

// Where Linux distributions keep each program: the first that exists is the one run.
var linuxPrograms = map[string][]string{
	"groupadd":  {"/usr/sbin/groupadd", "/sbin/groupadd"},
	"useradd":   {"/usr/sbin/useradd", "/sbin/useradd"},
	"usermod":   {"/usr/sbin/usermod", "/sbin/usermod"},
	"userdel":   {"/usr/sbin/userdel", "/sbin/userdel"},
	"groupdel":  {"/usr/sbin/groupdel", "/sbin/groupdel"},
	"install":   {"/usr/bin/install", "/bin/install"},
	"systemctl": {"/usr/bin/systemctl", "/bin/systemctl"},
	"nologin":   {"/usr/sbin/nologin", "/sbin/nologin", "/usr/bin/nologin", "/bin/false"},
}

// linuxProgram is the program called name on this system, or why install can't go on without it.
func linuxProgram(s State, name string) (string, error) {
	for _, path := range linuxPrograms[name] {
		if s.Programs[path] {
			return path, nil
		}
	}
	if name == "systemctl" {
		return "", errors.New("this system has no systemd (no systemctl): start skalet serve as the skalet user from " +
			"its own init system, with SKALET_DATA and SKALET_ACCOUNT_DIR set as skalet system install --dry-run shows")
	}
	return "", fmt.Errorf("this system has no %s (looked in %s)", name, strings.Join(linuxPrograms[name], ", "))
}

// linuxPrograms resolved for one plan; the first that is missing stops it.
func linuxTools(s State, names ...string) (map[string]string, error) {
	found := map[string]string{}
	for _, name := range names {
		path, err := linuxProgram(s, name)
		if err != nil {
			return nil, err
		}
		found[name] = path
	}
	return found, nil
}

func linuxInstall(l Layout, s State) (Plan, error) {
	t, err := linuxTools(s, "groupadd", "useradd", "usermod", "install", "systemctl", "nologin")
	if err != nil {
		return Plan{}, err
	}
	if err := refuseTakeover(l, s); err != nil {
		return Plan{}, err
	}
	p := Plan{Action: "install", Layout: l}
	add := func(step Step) { p.Steps = append(p.Steps, step) }
	add(programStep(l, s))
	add(Step{What: "Make the folder of Skalet's record, the administrator's",
		Command: []string{t["install"], "-d", "-m", "0755", dir(l.Record)}})
	if !s.UserExists || !s.GroupExists {
		add(recordStep(l, Made{User: l.User, Group: l.Group}, false))
	}
	if !s.GroupExists {
		add(Step{What: "Make the group skalet, a system group of its own",
			Command: []string{t["groupadd"], "--system", l.Group}})
	}
	if s.UserExists {
		add(Step{What: "Set the user skalet as Skalet runs it: its group, its home, no login",
			Command: []string{t["usermod"], "--gid", l.Group, "--home", l.Home, "--shell", t["nologin"], l.User}})
	} else {
		add(Step{What: "Make the user skalet: a system user, no login, its home Skalet's folder",
			Command: []string{t["useradd"], "--system", "--gid", l.Group, "--home-dir", l.Home, "--no-create-home",
				"--shell", t["nologin"], "--comment", shownName, l.User}})
	}
	add(recordStep(l, Made{User: l.User, Group: l.Group}, true))
	// Its home is in a folder only an administrator changes; what is in it is the user's, and placed from it.
	skalet := Owner{User: l.User, Group: l.Group}
	add(Step{What: "Make its home, its own and private (0700)",
		Command: []string{t["install"], "-d", "-m", "0700", "-o", l.User, "-g", l.Group, l.Home}})
	for _, folder := range []string{l.Data, l.Account} {
		placed := Placed{Under: l.Home, Path: strings.TrimPrefix(folder, l.Home+"/"), Owner: skalet}
		add(Step{What: "Make its " + placed.Path + " folder, its own and private (0700)", Folder: &placed})
	}
	p.Steps = append(p.Steps, ownerSteps(l, s.Person, skalet)...)
	add(Step{What: "Write the service's unit", Write: &Write{Path: l.Service, Mode: 0o644,
		Data: LinuxUnit(l)}})
	p.Steps = append(p.Steps, oldLogs(l)...)
	add(Step{What: "Have systemd read it", Command: []string{t["systemctl"], "daemon-reload"}})
	add(Step{What: "Start Skalet at every boot", Command: []string{t["systemctl"], "enable", unitName}})
	add(Step{What: "Start it now, or again with this program", Command: []string{t["systemctl"], "restart", unitName}})
	return p, nil
}

func linuxUninstall(l Layout, s State, purge bool) (Plan, error) {
	t, err := linuxTools(s, "userdel", "groupdel", "systemctl")
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Action: "uninstall", Layout: l}
	add := func(step Step) { p.Steps = append(p.Steps, step) }
	if s.Installed {
		add(Step{What: "Stop Skalet, and its start at boot", Command: []string{t["systemctl"], "disable", "--now", unitName},
			MayFail: true})
		add(Step{What: "Remove the service's unit", Remove: l.Service})
		add(Step{What: "Have systemd forget it", Command: []string{t["systemctl"], "daemon-reload"}})
	}
	p.Steps = append(p.Steps, ownerRemoval(l, s.Person)...)
	user, group, left := removable(l, s)
	if user {
		add(Step{What: "Remove the user skalet, which install made", Command: []string{t["userdel"], l.User}})
	}
	if group {
		// userdel takes the group too where the system made it with the user; then there is nothing left to do here.
		add(Step{What: "Remove the group skalet, which install made", Command: []string{t["groupdel"], l.Group},
			MayFail: true})
	}
	add(Step{What: "Remove Skalet's program", Remove: dir(l.Program)})
	add(Step{What: "Remove Skalet's record of its user and group", Remove: dir(l.Record)})
	p.Steps = append(p.Steps, oldLogs(l)...)
	p.Steps, p.Notes = keepOrPurge(p.Steps, l.Home, purge)
	p.Notes = append(left, p.Notes...)
	return p, nil
}

// keepOrPurge removes the folder of Skalet's data with --purge, and otherwise says it is kept.
func keepOrPurge(steps []Step, folder string, purge bool) ([]Step, []string) {
	if purge {
		return append(steps, Step{What: "Remove Skalet's folders and everything in them (--purge)", Remove: folder}), nil
	}
	return steps, []string{fmt.Sprintf("Skalet's folders stay in %s, with the apps' data and the runtimes' sign-ins: "+
		"skalet system uninstall --purge removes them too.", folder)}
}

// programStep puts this skalet in its own folder, both the owner's (Shared); a second install from the program there
// gives that one, and its folder, to the owner again.
func programStep(l Layout, s State) Step {
	folder := dir(l.Program)
	shared := Shared{Under: dir(folder), Name: base(folder), File: base(l.Program), From: s.Executable,
		Owner: Owner{User: s.Person.UID, Group: s.Person.GID}}
	what := "Put this skalet in its own folder, " + s.Person.Name + "'s, so they can update it with no " +
		"administrator; Skalet's own user only reads and runs it"
	if s.Executable == l.Program {
		shared.From = ""
		what = "Give Skalet's program and its folder to " + s.Person.Name + ", so they can update it with no " +
			"administrator; Skalet's own user only reads and runs it"
	}
	return Step{What: what, Shared: &shared}
}

// base is a path's last name, on any system.
func base(path string) string { return path[strings.LastIndexAny(path, `/\`)+1:] }

// dir is the folder a path is in, on any system (a Windows path keeps its backslashes).
func dir(path string) string {
	cut := strings.LastIndexAny(path, `/\`)
	if cut <= 0 {
		return path
	}
	return path[:cut]
}

// LinuxUnit is the service's systemd unit. Its hardening leaves what the runtimes' own sandboxes need: Claude Code's
// runs its commands in bubblewrap, and Codex's in Landlock and seccomp or, in its newer versions, bubblewrap too.
// Bubblewrap needs user namespaces, so RestrictNamespaces and PrivateUsers are left out, and a bubblewrap installed
// setuid needs new privileges, so NoNewPrivileges is left out. The unit keeps Skalet off people's homes and the system's own
// files, with a private /tmp and a /run/skalet anyone may read, for the launcher's address.
func LinuxUnit(l Layout) []byte {
	return []byte(`[Unit]
Description=Skalet, a host for web apps
Documentation=https://github.com/matapao/skalet
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=` + l.User + `
Group=` + l.Group + `
ExecStart=` + l.Program + ` serve --announce ` + l.Launcher + `
WorkingDirectory=` + l.Home + `
Environment=HOME=` + l.Home + `
Environment=SKALET_DATA=` + l.Data + `
Environment=SKALET_ACCOUNT_DIR=` + l.Account + `
RuntimeDirectory=skalet
RuntimeDirectoryMode=0755
UMask=0077
Restart=on-failure
RestartSec=5
StandardOutput=null
StandardError=null
ProtectSystem=full
ProtectHome=true
PrivateTmp=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
LockPersonality=true

[Install]
WantedBy=multi-user.target
`)
}
