package system

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Skalet's program goes in a folder of its own, both the owner's and readable by anyone (0755), copied whole; a second
// install from the program there gives it to the owner again; a link where the folder or the program goes is refused.
func TestTheProgramAndItsFolderAreTheOwners(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gives the owner the folder by its rights (icacls), not by an owner")
	}
	under := t.TempDir()
	from := filepath.Join(t.TempDir(), "skalet")
	if err := os.WriteFile(from, []byte("program"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Shared{Under: under, Name: "bin", File: "skalet", From: from, Owner: self()}
	if err := placeShared(s); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(under, "bin", "skalet")
	for path, want := range map[string]os.FileMode{filepath.Dir(program): sharedMode, program: sharedMode} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v", path, info, err)
		}
	}
	if data, _ := os.ReadFile(program); string(data) != "program" { // #nosec G304 -- the test's own temporary file
		t.Errorf("copied %q", data)
	}
	if err := os.Chmod(program, 0o600); err != nil {
		t.Fatal(err)
	}
	s.From = ""
	if err := placeShared(s); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(program); err != nil || info.Mode().Perm() != sharedMode {
		t.Errorf("the program there, given again: %v %v", info, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(program)); len(entries) != 1 {
		t.Errorf("left beside it: %v", entries)
	}
	// A link where the program's folder goes, or where the program is, stops the step.
	linked := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(linked, "bin")); err != nil {
		t.Fatal(err)
	}
	if err := placeShared(Shared{Under: linked, Name: "bin", File: "skalet", From: from, Owner: self()}); err == nil ||
		!strings.Contains(err.Error(), "isn't a folder") {
		t.Errorf("a linked folder: %v", err)
	}
	if err := os.Remove(program); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(from, program); err != nil {
		t.Fatal(err)
	}
	if err := placeShared(s); err == nil || !strings.Contains(err.Error(), "isn't Skalet's program") {
		t.Errorf("a link where the program is: %v", err)
	}
	for _, bad := range []Shared{{Under: under, Name: "../x", File: "skalet"}, {Under: under, Name: "bin", File: ""}} {
		if err := placeShared(bad); err == nil {
			t.Errorf("%+v placed", bad)
		}
	}
}

// Claiming a folder: the folder itself made the administrators' first, then all in it, after a look for links; a
// folder that is a link, or one with a link in it, is refused before anything in it changes.
func TestAClaimedFolderIsTheAdministratorsBeforeAnythingInIt(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "Skalet")
	if err := os.MkdirAll(filepath.Join(folder, "run"), 0o750); err != nil {
		t.Fatal(err)
	}
	var ran []string
	run := func(command []string) (string, error) {
		ran = append(ran, strings.Join(command[1:3], " "))
		return "", nil
	}
	if err := claim(Claim{Path: folder, System32: `C:\WINDOWS\System32`}, run); err != nil {
		t.Fatal(err)
	}
	inside := join(folder, "run")
	want := []string{folder + " /setowner", folder + " /reset", folder + " /inheritance:r", inside + " /setowner",
		inside + " /reset"}
	if strings.Join(ran, "|") != strings.Join(want, "|") {
		t.Errorf("ran %q, want %q", ran, want)
	}
	if runtime.GOOS == "windows" {
		return // a link here takes an administrator or developer mode on Windows
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(folder, "run", "elsewhere")); err != nil {
		t.Fatal(err)
	}
	ran = nil
	if err := claim(Claim{Path: folder, System32: `C:\WINDOWS\System32`}, run); err == nil ||
		!strings.Contains(err.Error(), "is a link") || len(ran) != 3 {
		t.Errorf("a link inside: %v, ran %q", err, ran)
	}
	link := filepath.Join(t.TempDir(), "Skalet")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	ran = nil
	if err := claim(Claim{Path: link}, run); err == nil || !strings.Contains(err.Error(), "isn't a folder") || ran != nil {
		t.Errorf("a linked folder: %v, ran %q", err, ran)
	}
	failing := func([]string) (string, error) { return "Access is denied.", errors.New("exit status 5") }
	if err := claim(Claim{Path: t.TempDir(), System32: `C:\WINDOWS\System32`}, failing); err == nil ||
		!strings.Contains(err.Error(), "Access is denied.") {
		t.Errorf("icacls failed: %v", err)
	}
}

// The Node install gives the service: absolute, there, outside every home, and Electron only with a program.
func TestTheNodeTheServiceIsGiven(t *testing.T) {
	there := func(string) bool { return true }
	n, err := CheckNode("darwin", "/Applications/Skalet.app/Contents/MacOS/Skalet", true, me["darwin"], there)
	if err != nil || n.Program != "/Applications/Skalet.app/Contents/MacOS/Skalet" || !n.Electron {
		t.Fatalf("%+v %v", n, err)
	}
	if n, err := CheckNode("linux", "", false, me["linux"], there); err != nil || n != (Node{}) {
		t.Fatalf("none: %+v %v", n, err)
	}
	if n, err := CheckNode("windows", `C:\Program Files\Skalet\Skalet.exe`, true, me["windows"], there); err != nil ||
		n.Program == "" {
		t.Fatalf("Windows: %+v %v", n, err)
	}
	for _, c := range []struct{ goos, program, says string }{
		{"darwin", "/Users/me/.nvm/versions/node/v26/bin/node", "home folder"},
		{"linux", "/home/me/node", "home folder"},
		{"linux", "/srv/people/me/node", "home folder"}, // where person's home is, below
		{"darwin", "relative/node", "absolute"},
		{"linux", `C:\node.exe`, "absolute"},
		{"windows", "/usr/bin/node", "absolute"},
		{"windows", `C:\Users\me\node.exe`, "home folder"},
		{"windows", `D:\Profiles\me\AppData\Local\node.exe`, "home folder"},
		{"linux", "/opt/../home/me/node", "goes up"},
		{"linux", "/opt/node\nx", "isn't a path"},
		{"windows", `C:\a"b\node.exe`, "isn't a path"},
	} {
		person := me[c.goos]
		if c.program == "/srv/people/me/node" {
			person.Home = "/srv/people/me"
		}
		if c.goos == "windows" && strings.HasPrefix(c.program, `D:`) {
			person.Home = `D:\Profiles\me\AppData\Local`
		}
		if _, err := CheckNode(c.goos, c.program, false, person, there); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s %s: %v", c.goos, c.program, err)
		}
	}
	if _, err := CheckNode("linux", "/opt/node", false, me["linux"], func(string) bool { return false }); err == nil ||
		!strings.Contains(err.Error(), "isn't a program that is there") {
		t.Errorf("missing: %v", err)
	}
	if _, err := CheckNode("linux", "", true, me["linux"], there); err == nil {
		t.Error("--node-electron alone taken")
	}
}

// Each system's definition gives serve the Node in its arguments, quoted as that system reads them, and status reads
// it back as it was; a definition without one gives none.
func TestEachDefinitionGivesTheNodeAndStatusReadsItBack(t *testing.T) {
	for _, n := range []Node{
		{Program: "/opt/Skalet & Co/100% $HOME \"node\"", Electron: true},
		{Program: "/usr/lib/node"},
	} {
		unit := LinuxUnit(layout("linux"), n)
		plist := MacPlist(layout("darwin"), n)
		if got := NodeOf(unit); got != n {
			t.Errorf("unit: %+v from\n%s", got, unit)
		}
		if got := NodeOf(plist); got != n {
			t.Errorf("plist: %+v from\n%s", got, plist)
		}
	}
	n := Node{Program: `C:\Program Files\Skalet & Co\Skalet.exe`, Electron: true}
	task := WindowsTask(layout("windows"), n)
	if got := NodeOf(utf16File(task)); got != n {
		t.Errorf("task: %+v from\n%s", got, task)
	}
	if !bytes.Contains(task, []byte(`--node "C:\Program Files\Skalet &amp; Co\Skalet.exe" --node-electron</Arguments>`)) {
		t.Errorf("the task's arguments:\n%s", task)
	}
	if !bytes.Contains(LinuxUnit(layout("linux"), Node{Program: "/usr/lib/node"}),
		[]byte("ExecStart=/usr/local/lib/skalet/skalet serve --announce /run/skalet/launcher --node /usr/lib/node\n")) {
		t.Error("a plain path goes as it is")
	}
	for _, none := range [][]byte{LinuxUnit(layout("linux"), Node{}), MacPlist(layout("darwin"), Node{}),
		utf16File(WindowsTask(layout("windows"), Node{})), nil} {
		if got := NodeOf(none); got != (Node{}) {
			t.Errorf("none: %+v", got)
		}
	}
	l := layout("linux")
	definition := LinuxUnit(l, Node{Program: "/opt/skalet-desktop", Electron: true})
	read := func(path string) ([]byte, error) {
		if path == l.Service {
			return definition, nil
		}
		return nil, os.ErrNotExist
	}
	st := ReadStatus(l, State{Installed: true}, read, nil)
	var out bytes.Buffer
	st.Print(&out)
	if !strings.Contains(out.String(), "Its Node: /opt/skalet-desktop (Electron, run as Node)") {
		t.Errorf("status:\n%s", out.String())
	}
	definition = LinuxUnit(l, Node{})
	out.Reset()
	ReadStatus(l, State{Installed: true}, read, nil).Print(&out)
	if !strings.Contains(out.String(), "Its Node: none given, so the node on its PATH") {
		t.Errorf("status without a Node:\n%s", out.String())
	}
	definition = LinuxUnit(l, Node{Program: "/usr/lib/node"})
	out.Reset()
	ReadStatus(l, State{Installed: true}, read, nil).Print(&out)
	if !strings.Contains(out.String(), "Its Node: /usr/lib/node\n") {
		t.Errorf("status with node:\n%s", out.String())
	}
	// The step that writes the definition says which Node it gives, and that Skalet's own user must reach it.
	s := linuxHere(State{Node: Node{Program: "/opt/skalet-desktop"}})
	p := must(InstallPlan(l, s))
	said := ""
	for _, step := range p.Steps {
		if step.Write != nil && step.Write.Path == l.Service {
			said = step.What
		}
	}
	if !strings.Contains(said, "the Node at /opt/skalet-desktop, which Skalet's own user must reach") {
		t.Errorf("the definition's step says %q", said)
	}
}

// The setup log is written whole, readable by anyone, its folder made where it is missing; never through a link.
func TestTheSetupLogIsKeptWhole(t *testing.T) {
	l := Layout{SetupLog: filepath.Join(t.TempDir(), "Skalet", "setup.log")}
	if err := KeepLog(l, []byte("  1. a step\nfailed: why\n")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(l.SetupLog)
	if err != nil || string(data) != "  1. a step\nfailed: why\n" {
		t.Fatalf("%q %v", data, err)
	}
	if info, err := os.Stat(l.SetupLog); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o644) {
		t.Errorf("mode %v %v", info, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	linked := filepath.Join(t.TempDir(), "Skalet")
	if err := os.Symlink(t.TempDir(), linked); err != nil {
		t.Fatal(err)
	}
	if err := KeepLog(Layout{SetupLog: filepath.Join(linked, "setup.log")}, nil); err == nil {
		t.Error("kept through a link")
	}
}

// --dry-run says how the program, its folder and a claimed folder are placed.
func TestPrintSaysThePlacementsAndTheClaim(t *testing.T) {
	var out bytes.Buffer
	Print(Plan{Action: "install", Layout: layout("darwin"), Steps: []Step{
		{What: "copy", Shared: &Shared{Under: "/L/Skalet", Name: "bin", File: "skalet", From: "/x/skalet",
			Owner: Owner{"501", "20"}}},
		{What: "give", Shared: &Shared{Under: "/L/Skalet", Name: "bin", File: "skalet", Owner: Owner{"501", "20"}}},
		{What: "claim", Claim: &Claim{Path: `C:\ProgramData\Skalet`}},
	}}, &out)
	for _, want := range []string{
		"copy /x/skalet to /L/Skalet/bin/skalet (0755), its folder /L/Skalet/bin (0755), both 501:20's",
		"give /L/Skalet/bin/skalet (0755) and its folder /L/Skalet/bin (0755) to 501:20's",
		`make C:\ProgramData\Skalet, and all in it, the administrators' alone`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	h := &host{}
	if err := Apply(Plan{Steps: []Step{{What: "a", Shared: &Shared{}}, {What: "b", Claim: &Claim{}}}}, h,
		&bytes.Buffer{}); err != nil || strings.Join(h.did, "|") != "shared  |claim " {
		t.Errorf("applied %q %v", h.did, err)
	}
}
