package system

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the golden files from the code")

// windowsEnv is a Windows environment with its folders where most computers have them.
func windowsEnv(name string) string {
	return map[string]string{"ProgramFiles": `C:\Program Files`, "ProgramData": `C:\ProgramData`,
		"SystemRoot": `C:\WINDOWS`}[name]
}

func layout(goos string) Layout { return LayoutFor(goos, windowsEnv) }

// Each system's service definition is exactly its golden file (go test ./internal/system -update writes them).
func TestServiceDefinitionsAreTheirGoldenFiles(t *testing.T) {
	for name, got := range map[string][]byte{
		"skalet.service":         LinuxUnit(layout("linux")),
		"app.skalet.serve.plist": MacPlist(layout("darwin")),
		"task.xml":               WindowsTask(layout("windows")),
	} {
		golden := filepath.Join("testdata", name)
		if *update {
			if err := os.WriteFile(golden, got, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden) // #nosec G304 -- the test's own golden files
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from its golden file:\n%s", name, got)
		}
	}
}

// Each system's folders: Skalet's own, apart from each other and from any person's home; Windows' from its
// environment, or where Windows usually keeps them when the environment says nothing absolute.
func TestLayouts(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		l := layout(goos)
		for _, a := range []string{l.Data, l.Account, l.Home} {
			if strings.HasPrefix(a, "/home/") || strings.HasPrefix(a, "/Users/") || !strings.Contains(a, "kalet") {
				t.Errorf("%s: %s is no folder of Skalet's own", goos, a)
			}
		}
		if strings.HasPrefix(l.Account, l.Data+"/") || strings.HasPrefix(l.Data, l.Account+"/") {
			t.Errorf("%s: the data and account folders are inside each other", goos)
		}
	}
	w := LayoutFor("windows", func(name string) string {
		return map[string]string{"ProgramFiles": `D:\Apps\`, "ProgramData": "relative", "SystemRoot": ""}[name]
	})
	if w.Program != `D:\Apps\Skalet\skalet.exe` || w.Launcher != `C:\ProgramData\Skalet\run\launcher` ||
		w.System32 != `C:\Windows\System32` {
		t.Errorf("Windows layout: %+v", w)
	}
}

// A computer with every Linux program, in Debian's places.
// me is the person who installs, as each system knows them.
var me = map[string]Person{
	"linux": {Name: "me", UID: "1000", GID: "1000", Home: "/home/me", Account: "/home/me/.config/Skalet"},
	"darwin": {Name: "me", UID: "501", GID: "20", Home: "/Users/me",
		Account: "/Users/me/Library/Application Support/Skalet"},
	"windows": {Name: "me", Home: `C:\Users\me\AppData\Local`, Account: `C:\Users\me\AppData\Local\Skalet`},
}

// madeHere is Skalet's record of the user and group install made, each with the id it has in s.
func madeHere(l Layout, s State) State {
	s.Made = &Made{User: l.User, UID: strconv.Itoa(s.UserID), Group: l.Group, GID: strconv.Itoa(s.GroupID)}
	return s
}

func linuxHere(extra State) State {
	s := extra
	s.Person = me["linux"]
	s.Programs = map[string]bool{}
	for _, candidates := range linuxPrograms {
		s.Programs[candidates[0]] = true
	}
	return s
}

func commands(p Plan) [][]string {
	out := make([][]string, 0, len(p.Steps))
	for _, step := range p.Steps {
		switch {
		case step.Command != nil:
			out = append(out, step.Command)
		case step.Write != nil:
			out = append(out, []string{"write", step.Write.Path, step.Write.From})
		case step.MakeDir != "":
			out = append(out, []string{"mkdir", step.MakeDir})
		case step.Remove != "":
			out = append(out, []string{"remove", step.Remove})
		case step.Gone != nil:
			out = append(out, append([]string{"gone"}, step.Gone...))
		case step.Owner != nil:
			out = append(out, []string{"token", step.Owner.Token.Full(), step.Owner.Hash.Full()})
		case step.Folder != nil:
			out = append(out, []string{"folder", step.Folder.Full(), step.Folder.Owner.User + ":" + step.Folder.Owner.Group})
		case step.Discard != nil:
			out = append(out, []string{"discard", step.Discard.Full()})
		case step.Record != nil && step.Record.Lookup:
			out = append(out, []string{"record", step.Record.Path, "ids looked up"})
		case step.Record != nil:
			out = append(out, []string{"record", step.Record.Path, step.Record.Made.UID + ":" + step.Record.Made.GID})
		case step.Shared != nil:
			s := step.Shared
			out = append(out, []string{"shared", s.Under, s.Name, s.File, s.From, s.Owner.User + ":" + s.Owner.Group})
		case step.Claim != nil:
			out = append(out, []string{"claim", step.Claim.Path, step.Claim.System32})
		case step.Batch != nil:
			out = append(out, []string{"batch", step.Batch.User, strconv.FormatBool(step.Batch.Grant), step.Batch.System32})
		}
	}
	return out
}

func TestLinuxInstallMakesTheUserTheFoldersAndTheUnit(t *testing.T) {
	l := layout("linux")
	p, err := InstallPlan(l, linuxHere(State{Executable: "/home/me/skalet"}))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"shared", "/usr/local/lib", "skalet", "skalet", "/home/me/skalet", "1000:1000"},
		{"/usr/bin/install", "-d", "-m", "0755", "/etc/skalet"},
		{"record", "/etc/skalet/own-user.json", ":"},
		{"/usr/sbin/groupadd", "--system", "skalet"},
		{"/usr/sbin/useradd", "--system", "--gid", "skalet", "--home-dir", "/var/lib/skalet", "--no-create-home",
			"--shell", "/usr/sbin/nologin", "--comment", "Skalet", "skalet"},
		{"record", "/etc/skalet/own-user.json", "ids looked up"},
		{"/usr/bin/install", "-d", "-m", "0700", "-o", "skalet", "-g", "skalet", "/var/lib/skalet"},
		{"folder", "/var/lib/skalet/data", "skalet:skalet"},
		{"folder", "/var/lib/skalet/account", "skalet:skalet"},
		{"folder", "/home/me/.config/Skalet", "1000:1000"},
		{"token", "/home/me/.config/Skalet/owner-token", "/var/lib/skalet/account/owner-token.sha256"},
		{"write", "/etc/systemd/system/skalet.service", ""},
		// Skalet keeps no log: the setup's an earlier Skalet kept goes.
		{"remove", "/var/log/skalet-setup.log"},
		{"/usr/bin/systemctl", "daemon-reload"},
		{"/usr/bin/systemctl", "enable", "skalet.service"},
		{"/usr/bin/systemctl", "restart", "skalet.service"},
	}
	if got := commands(p); !reflect.DeepEqual(got, want) {
		t.Errorf("plan:\n%q\nwant:\n%q", got, want)
	}
	// A second install: the user and group are there, the program is the installed one; it only sets them again.
	again, err := InstallPlan(l, madeHere(l, linuxHere(State{Executable: l.Program, UserExists: true,
		GroupExists: true, UserID: 990, GroupID: 989})))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range commands(again) {
		if c[0] == "write" && c[2] != "" || c[0] == "shared" && c[4] != "" || strings.HasSuffix(c[0], "useradd") ||
			strings.HasSuffix(c[0], "groupadd") {
			t.Errorf("a second install makes %q again", c)
		}
	}
	if got := commands(again)[2]; got[0] != "/usr/sbin/usermod" {
		t.Errorf("a second install sets the user with usermod, got %q", got)
	}
	if got := commands(again)[0]; !reflect.DeepEqual(got, []string{"shared", "/usr/local/lib", "skalet", "skalet", "",
		"1000:1000"}) {
		t.Errorf("a second install from the program there gives it to the owner again: %q", got)
	}
}

func TestLinuxWithoutItsProgramsSaysWhatIsMissing(t *testing.T) {
	s := linuxHere(State{})
	delete(s.Programs, "/usr/bin/systemctl")
	if _, err := InstallPlan(layout("linux"), s); err == nil || !strings.Contains(err.Error(), "no systemd") {
		t.Errorf("without systemctl: %v", err)
	}
	s = linuxHere(State{})
	delete(s.Programs, "/usr/sbin/useradd")
	if _, err := InstallPlan(layout("linux"), s); err == nil || !strings.Contains(err.Error(), "no useradd") {
		t.Errorf("without useradd: %v", err)
	}
	s = linuxHere(State{})
	delete(s.Programs, "/usr/sbin/nologin")
	s.Programs["/sbin/nologin"] = true
	p, err := InstallPlan(layout("linux"), s)
	if err != nil || !strings.Contains(strings.Join(p.Steps[4].Command, " "), "--shell /sbin/nologin") {
		t.Errorf("nologin where Fedora keeps it: %v %q", err, p.Steps[4].Command)
	}
}

func TestLinuxUninstallTakesAwayWhatInstallMadeAndKeepsTheData(t *testing.T) {
	l := layout("linux")
	p, err := UninstallPlan(l, madeHere(l, linuxHere(State{Installed: true, UserExists: true, GroupExists: true,
		UserID: 990, GroupID: 989})), false)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"/usr/bin/systemctl", "disable", "--now", "skalet.service"},
		{"remove", "/etc/systemd/system/skalet.service"},
		{"/usr/bin/systemctl", "daemon-reload"},
		{"discard", "/var/lib/skalet/account/owner-token.sha256"},
		{"discard", "/home/me/.config/Skalet/owner-token"},
		{"/usr/sbin/userdel", "skalet"},
		{"/usr/sbin/groupdel", "skalet"},
		{"remove", "/usr/local/lib/skalet"},
		{"remove", "/etc/skalet"},
		{"remove", "/var/log/skalet-setup.log"},
	}
	if got := commands(p); !reflect.DeepEqual(got, want) {
		t.Errorf("plan:\n%q\nwant:\n%q", got, want)
	}
	if len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "--purge") {
		t.Errorf("notes: %q", p.Notes)
	}
	purged, _ := UninstallPlan(l, linuxHere(State{}), true)
	if got := commands(purged); !reflect.DeepEqual(got[len(got)-1], []string{"remove", "/var/lib/skalet"}) ||
		len(purged.Notes) != 0 {
		t.Errorf("--purge, with nothing installed: %q %q", got, purged.Notes)
	}
}

func TestMacIDIsTheUsersOrTheFirstFreeRoleID(t *testing.T) {
	cases := []struct {
		s    State
		want int
	}{
		{State{UsedIDs: map[int]bool{450: true, 451: true}}, 452},
		{State{UserID: 470, UsedIDs: map[int]bool{450: true}}, 470},
		{State{GroupID: 480}, 480},
	}
	for _, c := range cases {
		if got, err := macID(c.s); err != nil || got != c.want {
			t.Errorf("%+v: %d %v", c.s, got, err)
		}
	}
	full := map[int]bool{}
	for id := macFirstID; id <= macLastID; id++ {
		full[id] = true
	}
	if _, err := macID(State{UsedIDs: full}); err == nil {
		t.Error("no id free, and no refusal")
	}
}

func TestMacInstallSetsEveryAttributeAtCreationAndNeverStaff(t *testing.T) {
	l := layout("darwin")
	p, err := InstallPlan(l, State{Executable: "/Users/me/skalet", UsedIDs: map[int]bool{450: true},
		Person: me["darwin"]})
	if err != nil {
		t.Fatal(err)
	}
	all := commands(p)
	joined := map[string]bool{}
	for _, c := range all {
		joined[strings.Join(c, " ")] = true
	}
	for _, want := range []string{
		"/usr/bin/dscl . -create /Groups/_skalet PrimaryGroupID 451",
		"/usr/bin/dscl . -create /Users/_skalet UniqueID 451",
		"/usr/bin/dscl . -create /Users/_skalet PrimaryGroupID 451",
		"/usr/bin/dscl . -create /Users/_skalet UserShell /usr/bin/false",
		"/usr/bin/dscl . -create /Users/_skalet NFSHomeDirectory /Library/Application Support/Skalet/home",
		"/usr/bin/dscl . -create /Users/_skalet IsHidden 1",
		// Skalet keeps no log: the setup's and the service's an earlier Skalet kept go.
		"remove /Library/Application Support/Skalet/setup.log",
		"remove /Library/Application Support/Skalet/serve.log",
		"/bin/launchctl bootstrap system /Library/LaunchDaemons/app.skalet.serve.plist",
	} {
		if !joined[want] {
			t.Errorf("no step %q in %q", want, all)
		}
	}
	for _, step := range p.Steps {
		if strings.Contains(strings.Join(step.Command, " "), "PrimaryGroupID 20") {
			t.Errorf("a step puts Skalet in staff: %q", step.Command)
		}
		if len(step.Command) > 0 && step.Command[0] == macDscl && step.Refused == "" {
			t.Errorf("a Directory Services step says nothing when macOS refuses it: %q", step.Command)
		}
	}
	if !joined["record /Library/Application Support/Skalet/own-user.json 451:451"] {
		t.Errorf("no record of the user and group install makes, with their ids, in %q", all)
	}
	gone := commands(darwinUninstall(l, madeHere(l, State{Installed: true, UserExists: true, GroupExists: true,
		UserID: 451, GroupID: 451}), true))
	want := [][]string{
		{"/bin/launchctl", "bootout", "system/app.skalet.serve"},
		{"remove", "/Library/LaunchDaemons/app.skalet.serve.plist"},
		{"discard", "/Library/Application Support/Skalet/account/owner-token.sha256"},
		{"/usr/bin/dscl", ".", "-delete", "/Users/_skalet"},
		{"/usr/bin/dscl", ".", "-delete", "/Groups/_skalet"},
		{"remove", "/Library/Application Support/Skalet/bin"},
		{"remove", "/Library/Application Support/Skalet/own-user.json"},
		{"remove", "/Library/Application Support/Skalet/run"},
		{"remove", "/Library/Application Support/Skalet/setup.log"},
		{"remove", "/Library/Application Support/Skalet/serve.log"},
		{"remove", "/Library/Application Support/Skalet"},
	}
	if !reflect.DeepEqual(gone, want) {
		t.Errorf("uninstall --purge:\n%q\nwant:\n%q", gone, want)
	}
}

// Where macOS refuses a change to its users, the step says the whole command to run in Terminal and its own, never
// an osascript prompt, which macOS refuses too.
func TestMacRefusalsNameTheCommandToRunInTerminal(t *testing.T) {
	gone := darwinUninstall(layout("darwin"), madeHere(layout("darwin"), State{UserExists: true, UserID: 451}), false)
	refused := ""
	for _, step := range gone.Steps {
		if len(step.Command) > 0 && step.Command[0] == macDscl {
			refused = step.Refused
			break
		}
	}
	for _, want := range []string{"sudo skalet system uninstall", "sudo /usr/bin/dscl . -delete /Users/_skalet",
		"osascript", "Full Disk Access"} {
		if !strings.Contains(refused, want) {
			t.Errorf("no %q in %q", want, refused)
		}
	}
	made, _ := darwinInstall(layout("darwin"), State{})
	for _, step := range made.Steps {
		if len(step.Command) > 0 && step.Command[0] == macDscl &&
			!strings.Contains(step.Refused, "sudo skalet system install. To take only this step: sudo "+shown(step.Command)) {
			t.Errorf("%q says %q", step.Command, step.Refused)
		}
	}
}

func TestWindowsInstallMakesAStandardUserAndABootTask(t *testing.T) {
	l := layout("windows")
	p, err := InstallPlan(l, State{Executable: `C:\Users\me\skalet.exe`, Person: me["windows"]})
	if err != nil {
		t.Fatal(err)
	}
	all := commands(p)
	if all[0][0] != "claim" || all[0][1] != `C:\ProgramData\Skalet` || all[1][0] != "mkdir" || all[2][0] != "write" ||
		all[5][0] != "record" {
		t.Errorf("first Skalet's folder claimed, then the program, then the record of the user install makes: %q",
			all[:6])
	}
	if strings.Join(all[3], " ") != `C:\WINDOWS\System32\icacls.exe C:\Program Files\Skalet /reset /T /C /Q` ||
		strings.Join(all[4], " ") != `C:\WINDOWS\System32\icacls.exe C:\Program Files\Skalet /grant:r me:(OI)(CI)M /C /Q` {
		t.Errorf("the program's folder, the owner's to change: %q", all[3:5])
	}
	user := all[6]
	if user[0] != `C:\WINDOWS\System32\net.exe` || user[3] != password || user[4] != "/add" {
		t.Errorf("the user: %q", user)
	}
	for _, c := range all {
		if strings.Contains(strings.Join(c, " "), "Administrators") || strings.Contains(strings.Join(c, " "), "localgroup") {
			t.Errorf("a step makes skalet an administrator: %q", c)
		}
	}
	if last := all[len(all)-1]; strings.Join(last, " ") != `C:\WINDOWS\System32\schtasks.exe /Run /TN Skalet` {
		t.Errorf("last step: %q", last)
	}
	again := commands(must(windowsInstall(l, madeHere(l, State{Executable: l.Program, UserExists: true,
		Installed: true}))))
	// A second install stops the task and every program running as skalet first (a Skalet that restarted itself for an
	// update is no longer the task's), gives the user this run's password and the task the same one.
	if again[0][1] != "/End" || strings.Join(again[1], " ") != `C:\WINDOWS\System32\taskkill.exe /F /T /FI USERNAME eq skalet` ||
		again[2][0] != "claim" ||
		strings.Join(again[6], " ") != `C:\WINDOWS\System32\net.exe user skalet `+password+` /active:yes /passwordchg:no /expires:never` {
		t.Errorf("a second install: %q", again)
	}
	for _, steps := range [][][]string{all, again} {
		granted, registered := -1, -1
		for i, c := range steps {
			if strings.Join(c, " ") == `batch skalet true C:\WINDOWS\System32` {
				granted = i
			}
			if strings.Join(c, " ") == `C:\WINDOWS\System32\schtasks.exe /Create /TN Skalet /XML C:\ProgramData\Skalet\task.xml `+
				`/RU skalet /RP `+password+` /F` {
				registered = i
			}
		}
		if granted < 0 || registered < granted {
			t.Errorf("the batch logon right before the task, registered with the run's password: %q", steps)
		}
	}
	gone := commands(windowsUninstall(l, madeHere(l, State{Installed: true, UserExists: true})))
	if strings.Join(gone[1], " ") != `C:\WINDOWS\System32\taskkill.exe /F /T /FI USERNAME eq skalet` ||
		gone[3][1] != `C:\ProgramData\Skalet\owner-token.sha256` ||
		strings.Join(gone[4], " ") != `batch skalet false C:\WINDOWS\System32` || gone[5][len(gone[5])-1] != "/delete" ||
		gone[len(gone)-1][1] != `C:\ProgramData\Skalet` {
		t.Errorf("uninstall takes the right away before the user goes: %q", gone)
	}
}
