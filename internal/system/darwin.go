package system

import (
	"errors"
	"strconv"
)

// The programs macOS's own steps take, where macOS keeps them.
const (
	macDscl      = "/usr/bin/dscl"
	macInstall   = "/usr/bin/install"
	macLaunchctl = "/bin/launchctl"
)

// macRefused is what a Directory Services step says when macOS refuses it (eDSPermissionError, -14120), for a person
// in a terminal. On macOS 26.5 a root process elevated through osascript's "with administrator privileges" could make
// a user's record but neither change nor delete it, so Skalet never goes that way. macOS's Installer may: the script of
// an installer package, which its package_script_service runs as root, made a group and a user with every attribute,
// changed one later, and deleted both (macOS 26.5, 2026-11-30). That is how the installer sets Skalet up on a Mac:
// an installer package of its own whose script runs skalet system install --owner. Terminal with sudo is the other
// way, perhaps only once Terminal has Full Disk Access. It names the whole command and this step's own.
func macRefused(action string, command []string) string {
	return "macOS refused to change its users from this program; an osascript prompt for administrator rights is " +
		"refused too. In Terminal, run: sudo skalet system " + action + ". To take only this step: sudo " +
		shown(command) + ". If Terminal is refused as well, give it Full Disk Access in System Settings › Privacy & " +
		"Security, and run it again."
}

// macID is the id for Skalet's user and group: the one they have, else the first free in macOS's role-account range.
func macID(s State) (int, error) {
	if s.UserID > 0 {
		return s.UserID, nil
	}
	if s.GroupID > 0 {
		return s.GroupID, nil
	}
	for id := macFirstID; id <= macLastID; id++ {
		if !s.UsedIDs[id] {
			return id, nil
		}
	}
	return 0, errors.New("macOS has no user or group id free from 450 to 499 for Skalet's user")
}

func darwinInstall(l Layout, s State) (Plan, error) {
	if s.IdentityProblem != "" {
		return Plan{}, errors.New(s.IdentityProblem)
	}
	if err := refuseTakeover(l, s); err != nil {
		return Plan{}, err
	}
	id, err := macID(s)
	if err != nil {
		return Plan{}, err
	}
	gid := id
	if s.GroupID > 0 {
		gid = s.GroupID
	}
	p := Plan{Action: "install", Layout: l}
	add := func(step Step) { p.Steps = append(p.Steps, step) }
	add(Step{What: "Make Skalet's folder, the administrator's",
		Command: []string{macInstall, "-d", "-m", "0755", "-o", "root", "-g", "wheel", l.Base}})
	add(programStep(l, s))
	add(recordStep(l, Made{User: l.User, UID: strconv.Itoa(id), Group: l.Group, GID: strconv.Itoa(gid)}, false))
	// Every attribute set as the record is made, never left to change later: a role account made by sysadminctl
	// gets /var/empty, /usr/bin/false and the staff group, which root here could not change afterwards.
	group := "/Groups/" + l.Group
	for _, attribute := range [][]string{
		nil, {"PrimaryGroupID", strconv.Itoa(gid)}, {"RealName", shownName}, {"Password", "*"},
	} {
		command := append([]string{macDscl, ".", "-create", group}, attribute...)
		add(Step{What: "Set Skalet's own group, " + l.Group + ", never staff" + attributeOf(attribute),
			Command: command, Refused: macRefused("install", command)})
	}
	user := "/Users/" + l.User
	for _, attribute := range [][]string{
		nil, {"UniqueID", strconv.Itoa(id)}, {"PrimaryGroupID", strconv.Itoa(gid)}, {"UserShell", "/usr/bin/false"},
		{"NFSHomeDirectory", l.Home}, {"RealName", shownName}, {"Password", "*"}, {"IsHidden", "1"},
	} {
		command := append([]string{macDscl, ".", "-create", user}, attribute...)
		add(Step{What: "Set Skalet's own user, " + l.User + ", hidden and with no login" + attributeOf(attribute),
			Command: command, Refused: macRefused("install", command)})
	}
	// Each in Skalet's folder, which only an administrator changes; what is in them is the user's, and placed.
	add(Step{What: "Make its home, its data folder and its account folder, each its own and private (0700)",
		Command: []string{macInstall, "-d", "-m", "0700", "-o", l.User, "-g", l.Group, l.Home, l.Data, l.Account}})
	add(Step{What: "Make the folder of the launcher's address, which anyone on this Mac may read",
		Command: []string{macInstall, "-d", "-m", "0755", "-o", l.User, "-g", l.Group, l.Run}})
	p.Steps = append(p.Steps, ownerSteps(l, s.Person, Owner{User: strconv.Itoa(id), Group: strconv.Itoa(gid)})...)
	add(Step{What: "Write the LaunchDaemon", Write: &Write{Path: l.Service, Mode: 0o644,
		Data: MacPlist(l)}})
	add(Step{What: "Stop Skalet if it runs, to start it with this program", MayFail: true,
		Command: []string{macLaunchctl, "bootout", "system/" + macLabel}})
	// launchd opens the log as it finds it, whoever it opens it as: Skalet's own user writes to it through its group.
	add(Step{What: "Start Skalet's log anew: " + s.Person.Name + "'s alone to read, and Skalet's own user's to write " +
		"(0420)", Command: []string{macInstall, "-m", "0420", "-o", s.Person.UID, "-g", strconv.Itoa(gid),
		"/dev/null", l.Log}})
	add(Step{What: "Start Skalet now and at every boot",
		Command: []string{macLaunchctl, "bootstrap", "system", l.Service}})
	return p, nil
}

// attributeOf names a record's attribute in a step's sentence.
func attributeOf(attribute []string) string {
	if attribute == nil {
		return ": the record"
	}
	return ": " + attribute[0]
}

func darwinUninstall(l Layout, s State, purge bool) Plan {
	p := Plan{Action: "uninstall", Layout: l}
	add := func(step Step) { p.Steps = append(p.Steps, step) }
	if s.Installed {
		add(Step{What: "Stop Skalet", Command: []string{macLaunchctl, "bootout", "system/" + macLabel}, MayFail: true})
		add(Step{What: "Remove the LaunchDaemon", Remove: l.Service})
	}
	p.Steps = append(p.Steps, ownerRemoval(l, s.Person)...)
	user, group, left := removable(l, s)
	if user {
		command := []string{macDscl, ".", "-delete", "/Users/" + l.User}
		add(Step{What: "Remove the user " + l.User + ", which install made", Command: command,
			Refused: macRefused("uninstall", command)})
	}
	if group {
		command := []string{macDscl, ".", "-delete", "/Groups/" + l.Group}
		add(Step{What: "Remove the group " + l.Group + ", which install made", Command: command,
			Refused: macRefused("uninstall", command)})
	}
	add(Step{What: "Remove Skalet's program", Remove: dir(l.Program)})
	add(Step{What: "Remove Skalet's record of its user and group", Remove: l.Record})
	add(Step{What: "Remove the launcher's address", Remove: l.Run})
	p.Steps, p.Notes = keepOrPurge(p.Steps, l.Base, purge)
	p.Notes = append(left, p.Notes...)
	return p
}

// openShortcut is the Open Skalet shortcut’s bundle identifier: the LaunchDaemon names it, so macOS's notice of a new
// background item, and Login Items in System Settings, show the app rather than a bare program.
const openShortcut = "app.skalet.open"

// MacPlist is the LaunchDaemon: Skalet as its own user, given n, its folders in its environment (HOME among them, so
// the runtimes' folders and sign-ins live under Skalet's own home, not /var/empty), started at boot and again if it
// ends by failing. Umask 63 is 0077: what it makes is its own. What it says goes to its log, which install made.
func MacPlist(l Layout) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + macLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + l.Program + `</string>
		<string>serve</string>
		<string>--announce</string>
		<string>` + l.Launcher + `</string>` + `
	</array>
	<key>AssociatedBundleIdentifiers</key>
	<array>
		<string>` + openShortcut + `</string>
	</array>
	<key>UserName</key>
	<string>` + l.User + `</string>
	<key>GroupName</key>
	<string>` + l.Group + `</string>
	<key>EnvironmentVariables</key>
	<dict>
		<key>HOME</key>
		<string>` + l.Home + `</string>
		<key>SKALET_DATA</key>
		<string>` + l.Data + `</string>
		<key>SKALET_ACCOUNT_DIR</key>
		<string>` + l.Account + `</string>
	</dict>
	<key>WorkingDirectory</key>
	<string>` + l.Home + `</string>
	<key>Umask</key>
	<integer>63</integer>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>StandardOutPath</key>
	<string>` + l.Log + `</string>
	<key>StandardErrorPath</key>
	<string>` + l.Log + `</string>
</dict>
</plist>
`)
}
