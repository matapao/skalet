package system

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"math/big"
	"strings"
	"unicode/utf16"
)

// hiddenUsers is where Windows lists the users its sign-in screen doesn't show.
const hiddenUsers = `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon\SpecialAccounts\UserList`

// The well-known groups the launcher's folder names by SID, the same in every language: SYSTEM, Administrators and
// Users.
const (
	sidSystem = "*S-1-5-18"
	sidAdmins = "*S-1-5-32-544"
	sidUsers  = "*S-1-5-32-545"
)

// passwordChars is the user's password length: net user asks to confirm on stdin, which no one answers here, for one
// longer than 14. No one signs in with it (only Windows' Task Scheduler keeps it, to start the task as the user), so 14
// random characters of 67 suffice.
const passwordChars = 14

// Skalet starts as its own user at boot through a scheduled task, not a Windows service: registering a service and
// its account takes the Service Control Manager's API, which Go's standard library doesn't have. The task runs with
// the user's password, which this run makes, gives the user and hands Task Scheduler, and which only Windows keeps
// (LSA). A task as another user without a stored password (S4U) is refused at registration, even to an administrator,
// and one with its password starts only once the user may log on as a batch job, which Windows gives standard users
// nowhere (checked on a Windows runner, 1 December 2026).
func windowsInstall(l Layout, s State) (Plan, error) {
	if err := refuseTakeover(l, s); err != nil {
		return Plan{}, err
	}
	run := func(program string, args ...string) []string {
		return append([]string{l.System32 + `\` + program}, args...)
	}
	p := Plan{Action: "install", Layout: l}
	add := func(step Step) { p.Steps = append(p.Steps, step) }
	if s.Installed {
		add(Step{What: "Stop Skalet if it runs, so its program can be replaced", MayFail: true,
			Command: run("schtasks.exe", "/End", "/TN", taskName)})
		add(endPrograms(l, run))
	}
	// Skalet's folder in ProgramData, which any user may have made first, is the administrators' alone before
	// anything of Skalet's goes in it: the record, the launcher's address, the owner's token's hash and the task.
	add(Step{What: "Make Skalet's folder the administrators' alone, whoever made it first",
		Claim: &Claim{Path: l.Base, System32: l.System32}})
	programs := dir(l.Program)
	add(Step{What: "Make the folder for Skalet's program", MakeDir: programs})
	if !strings.EqualFold(s.Executable, l.Program) {
		add(Step{What: "Copy this skalet there", Write: &Write{Path: l.Program, Mode: 0o755, From: s.Executable}})
	}
	add(Step{What: "Give it the rights of Program Files again, with no one else's added",
		Command: run("icacls.exe", programs, "/reset", "/T", "/C", "/Q")})
	add(Step{What: "Let " + s.Person.Name + " change Skalet's program there, so their desktop app updates it with no " +
		"administrator; skalet, as every user, only reads and runs it",
		Command: run("icacls.exe", programs, "/grant:r", s.Person.Name+":(OI)(CI)M", "/C", "/Q")})
	if !s.UserExists {
		add(recordStep(l, Made{User: l.User}, false))
	}
	if s.UserExists {
		add(Step{What: "Give the user skalet this run's password, for its task, and keep it as Skalet runs it: active, " +
			"its password never changed by it",
			Command: run("net.exe", "user", l.User, password, "/active:yes", "/passwordchg:no", "/expires:never")})
	} else {
		add(Step{What: "Make the user skalet: a standard user, not an administrator, with this run's password, for its task",
			Command: run("net.exe", "user", l.User, password, "/add", "/fullname:"+shownName,
				"/comment:Skalet's own user, for its service", "/passwordchg:no", "/expires:never")})
	}
	add(Step{What: "Let skalet log on as a batch job, as its task needs to start",
		Batch: &BatchLogon{User: l.User, Grant: true, System32: l.System32}})
	add(Step{What: "Leave it off the sign-in screen",
		Command: run("reg.exe", "add", hiddenUsers, "/v", l.User, "/t", "REG_DWORD", "/d", "0", "/f")})
	add(Step{What: "Make the folder of the launcher's address", MakeDir: l.Run})
	add(Step{What: "Let skalet write there, and anyone on this computer read it, nothing more",
		Command: run("icacls.exe", l.Run, "/inheritance:r", "/grant:r", l.User+":(OI)(CI)M",
			sidSystem+":(OI)(CI)F", sidAdmins+":(OI)(CI)F", sidUsers+":(OI)(CI)RX")})
	p.Steps = append(p.Steps, ownerSteps(l, s.Person, Owner{})...)
	add(Step{What: "Write the task's definition" + s.Node.said(), Write: &Write{Path: l.Service, Mode: 0o644,
		Data: WindowsTask(l, s.Node), UTF16: true}})
	add(Step{What: "Have Windows start Skalet as skalet at every boot, with its password, which only Windows keeps",
		Command: run("schtasks.exe", "/Create", "/TN", taskName, "/XML", l.Service, "/RU", l.User, "/RP", password, "/F")})
	add(Step{What: "Start it now", Command: run("schtasks.exe", "/Run", "/TN", taskName)})
	return p, nil
}

func windowsUninstall(l Layout, s State) Plan {
	run := func(program string, args ...string) []string {
		return append([]string{l.System32 + `\` + program}, args...)
	}
	p := Plan{Action: "uninstall", Layout: l}
	add := func(step Step) { p.Steps = append(p.Steps, step) }
	if s.Installed {
		add(Step{What: "Stop Skalet", Command: run("schtasks.exe", "/End", "/TN", taskName), MayFail: true})
		add(endPrograms(l, run))
		add(Step{What: "Remove its task", Command: run("schtasks.exe", "/Delete", "/TN", taskName, "/F")})
	}
	p.Steps = append(p.Steps, ownerRemoval(l, s.Person)...)
	user, _, left := removable(l, s)
	if user {
		add(Step{What: "Take skalet's right to log on as a batch job away, before the user goes",
			Batch: &BatchLogon{User: l.User, System32: l.System32}})
		add(Step{What: "Remove the user skalet, which install made", Command: run("net.exe", "user", l.User, "/delete")})
	}
	add(Step{What: "Take it off the sign-in screen's list", MayFail: true,
		Command: run("reg.exe", "delete", hiddenUsers, "/v", l.User, "/f")})
	add(Step{What: "Remove Skalet's program", Remove: dir(l.Program)})
	add(Step{What: "Remove the launcher's address and the task's definition", Remove: l.Base})
	p.Notes = append(p.Notes, left...)
	p.Notes = append(p.Notes, `Skalet's data and the runtimes' sign-ins stay in the skalet user's profile `+
		`(C:\Users\skalet): remove it in System Properties › Advanced › User Profiles.`)
	return p
}

// WindowsTask is the scheduled task: Skalet as skalet, with its password (registered by schtasks /RU /RP, kept by Task
// Scheduler in Windows' protected store, never by Skalet; a logon with a password also gives the account Windows' own
// per-user protection, DPAPI, for later), at boot, with the least privilege, started again a minute after it fails, and
// never stopped for running long. Its folders are
// the defaults in skalet's own profile, which Windows loads for the task: a task can't set the environment, so n goes
// in serve's arguments, each path in quotes, as Windows' command lines take them.
func WindowsTask(l Layout, n Node) []byte {
	args := ""
	if n.Program != "" {
		args = ` --node "` + xmlText(n.Program) + `"`
		if n.Electron {
			args += " --node-electron"
		}
	}
	return []byte(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Skalet, a host for web apps, as its own user.</Description>
  </RegistrationInfo>
  <Triggers>
    <BootTrigger>
      <Enabled>true</Enabled>
    </BootTrigger>
  </Triggers>
  <Principals>
    <Principal id="Skalet">
      <UserId>` + l.User + `</UserId>
      <LogonType>Password</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Skalet">
    <Exec>
      <Command>` + l.Program + `</Command>
      <Arguments>serve --announce "` + l.Launcher + `"` + args + `</Arguments>
      <WorkingDirectory>` + l.Base + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`)
}

// utf16File is text as Windows' Task Scheduler reads an XML file: UTF-16, little-endian, after a byte order mark.
func utf16File(text []byte) []byte {
	units := utf16.Encode([]rune(string(text)))
	out := make([]byte, 0, 2+2*len(units))
	out = append(out, 0xff, 0xfe)
	for _, unit := range units {
		out = binary.LittleEndian.AppendUint16(out, unit)
	}
	return out
}

// newPassword is passwordChars random characters with a capital, a small letter, a digit and a sign among them, as
// Windows' complexity rule asks.
func newPassword() (string, error) {
	classes := []string{"ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "!#%+-=?@^_"}
	all := strings.Join(classes, "")
	pick := func(from string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(from))))
		if err != nil {
			return 0, err
		}
		return from[n.Int64()], nil
	}
	out := make([]byte, passwordChars)
	for i := range out {
		from := all
		if i < len(classes) {
			from = classes[i]
		}
		c, err := pick(from)
		if err != nil {
			return "", errors.New("no randomness for a password")
		}
		out[i] = c
	}
	// The first four are one of each class; shuffled, so none sits where it is expected.
	for i := len(out) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", errors.New("no randomness for a password")
		}
		j := n.Int64()
		out[i], out[j] = out[j], out[i]
	}
	return string(out), nil
}

// endPrograms ends every program running as Skalet's user, its apps' among them: a Skalet that restarted itself for an
// update runs as a program of its own, which schtasks /End no longer reaches, and holds its program open. Nothing to
// end is nothing to do.
func endPrograms(l Layout, run func(program string, args ...string) []string) Step {
	return Step{What: "End every program running as " + l.User + ", Skalet's and its apps'", MayFail: true,
		Command: run("taskkill.exe", "/F", "/T", "/FI", "USERNAME eq "+l.User)}
}
