// Package system sets Skalet up as a service of its own OS user: a standard user, never an administrator, with no
// login and no screen, which the system starts at boot (skalet system install), and takes it away again (skalet
// system uninstall). Installing is the one thing Skalet asks administrator rights for; the service itself runs as
// that user and refuses those rights (device.Privileged). Every change goes through the system's own fixed programs,
// by absolute path and with its arguments as a list, never a shell; a plan says each step before any is taken, and
// --dry-run prints it and changes nothing.
package system

import (
	"strings"

	"skalet.app/skalet/internal/owner"
)

// The user's name on each system: macOS keeps an underscore for the users of its own services, which also hides
// them from the login window.
const (
	unixUser  = "skalet"
	macUser   = "_skalet"
	macLabel  = "app.skalet.serve" // the LaunchDaemon's label
	unitName  = "skalet.service"   // systemd's unit
	taskName  = "Skalet"           // Windows' scheduled task
	shownName = "Skalet"           // the user's full name, wherever a system shows one
)

// macOS role accounts: sysadminctl takes only 450 to 499 for them, and an id under 500 keeps a user out of the login
// window, so Skalet's user and group take the first id free in that range.
const (
	macFirstID = 450
	macLastID  = 499
)

// Layout is where Skalet's user, program, folders and service live on one system.
type Layout struct {
	OS    string // linux, darwin or windows
	User  string
	Group string
	// Program is where install copies skalet. It and its own folder are the owner's, so they can replace it as
	// Skalet updates without asking for an administrator; Skalet's own user reads and runs it and never changes it. The
	// folder that holds its folder is an administrator's, so no one else swaps the folder on the way.
	Program string
	// Record is Skalet's record of the user and group install made (Made), where only an administrator writes: never
	// beside the program, whose folder is the owner's.
	Record string
	// SetupLog is what the last install or uninstall said, step by step (--keep-log): no secret, readable by anyone,
	// for diagnostics to say why a setup failed.
	SetupLog string
	// Home is the user's home: HOME for the runtimes, whose own folders and sign-ins live under it.
	Home string
	// Data and Account are Skalet's two folders (SKALET_DATA and SKALET_ACCOUNT_DIR), private to the user; on Windows
	// they are the defaults in the user's own profile, which a scheduled task can't name otherwise.
	Data, Account string
	// Run holds Launcher, the one file anyone on the computer may read: the launcher's address, no secret.
	Run, Launcher string
	// OwnerHash is the owner's token's SHA-256, which Skalet's own user reads to know the owner (internal/owner).
	OwnerHash string
	// Service is the unit, the plist or the task's XML.
	Service string
	// Log is the service's log where the system keeps it in a file, as launchd does on macOS: what Skalet says, which
	// its own user writes and the owner alone reads (skalet logs). "" where the system keeps it itself (Linux: systemd's
	// journal) or keeps nothing (Windows: Task Scheduler).
	Log string
	// Base is the folder that holds Skalet's folders, where a system has one (macOS, and Windows' ProgramData).
	Base string
	// System32 is where Windows keeps the programs its steps take (net, reg, icacls, schtasks).
	System32 string
}

// LayoutFor is the layout on goos. env reads the environment Windows' folders come from (ProgramFiles, ProgramData,
// SystemRoot).
func LayoutFor(goos string, env func(string) string) Layout {
	switch goos {
	case "darwin":
		base := "/Library/Application Support/Skalet"
		return Layout{
			OS: goos, User: macUser, Group: macUser, Base: base,
			Program: base + "/bin/skalet", Record: base + "/" + madeFile, SetupLog: base + "/setup.log",
			Home: base + "/home", Data: base + "/data", Account: base + "/account",
			Run: base + "/run", Launcher: base + "/run/launcher", OwnerHash: base + "/account/" + owner.HashFile,
			Service: "/Library/LaunchDaemons/" + macLabel + ".plist", Log: base + "/serve.log",
		}
	case "windows":
		files := windowsFolder(env("ProgramFiles"), `C:\Program Files`)
		data := windowsFolder(env("ProgramData"), `C:\ProgramData`)
		base := winJoin(data, shownName)
		return Layout{
			OS: goos, User: unixUser, Group: unixUser, Base: base,
			System32: winJoin(windowsFolder(env("SystemRoot"), `C:\Windows`), "System32"),
			Program:  winJoin(files, shownName, "skalet.exe"),
			Record:   winJoin(base, madeFile), SetupLog: winJoin(base, "setup.log"),
			Run: winJoin(base, "run"), Launcher: winJoin(base, "run", "launcher"),
			Service: winJoin(base, "task.xml"), OwnerHash: winJoin(base, owner.HashFile),
		}
	default:
		home := "/var/lib/skalet"
		return Layout{
			OS: "linux", User: unixUser, Group: unixUser,
			Program: "/usr/local/lib/skalet/skalet", Record: "/etc/skalet/" + madeFile,
			SetupLog: "/var/log/skalet-setup.log",
			Home:     home, Data: home + "/data", Account: home + "/account",
			Run: "/run/skalet", Launcher: "/run/skalet/launcher", OwnerHash: home + "/account/" + owner.HashFile,
			Service: "/etc/systemd/system/" + unitName,
		}
	}
}

// winJoin joins a Windows path the same on every system the plan is made or tested on.
func winJoin(parts ...string) string { return strings.Join(parts, `\`) }

// windowsFolder is an absolute folder from the environment, else the usual one.
func windowsFolder(value, usual string) string {
	if value == "" || !strings.Contains(value, `:\`) {
		return usual
	}
	return strings.TrimRight(value, `\`)
}
