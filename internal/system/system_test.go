package system

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// host stands in for the computer: it notes each action, and fails the commands it is told to.
type host struct {
	did  []string
	fail map[string]string // a command's first argument after the program, and what the program says as it fails
}

func (h *host) Run(command []string) (string, error) {
	h.did = append(h.did, "run "+strings.Join(command, " "))
	if said, ok := h.fail[command[1]]; ok {
		return said, errors.New("exit status 1")
	}
	return "", nil
}
func (h *host) Write(w Write) error    { h.did = append(h.did, "write "+w.Path); return nil }
func (h *host) MakeDir(p string) error { h.did = append(h.did, "mkdir "+p); return nil }
func (h *host) Remove(p string) error  { h.did = append(h.did, "remove "+p); return nil }
func (h *host) Password() (string, error) {
	return "Stand-in-9!pw", nil
}
func (h *host) OwnerToken(t OwnerToken) error {
	h.did = append(h.did, "token "+t.Token.Full()+" "+t.Hash.Full())
	return nil
}
func (h *host) Folder(p Placed) error  { h.did = append(h.did, "folder "+p.Full()); return nil }
func (h *host) Discard(p Placed) error { h.did = append(h.did, "discard "+p.Full()); return nil }
func (h *host) Record(r Record) error  { h.did = append(h.did, "record "+r.Path); return nil }
func (h *host) Shared(s Shared) error {
	h.did = append(h.did, "shared "+s.Under+" "+s.Name)
	return nil
}
func (h *host) Claim(c Claim) error { h.did = append(h.did, "claim "+c.Path); return nil }
func (h *host) BatchLogon(b BatchLogon) error {
	h.did = append(h.did, fmt.Sprintf("batch %s %v", b.User, b.Grant))
	return nil
}

// --dry-run shows every step: each command as the person would type it, each file's text, the password as what it
// is and never a value, and what the plan leaves.
func TestMacAccountLookupWhenDirectoryEnumerationIsUnavailable(t *testing.T) {
	l := layout("darwin")
	look := Lookups{Run: func([]string) (string, error) { return "", errors.New("unavailable") }, Exists: func(string) bool { return false }}
	state := Look(l, "", look)
	if _, err := darwinInstall(l, state); err == nil {
		t.Fatal("allocated an unverified service ID")
	}
	look.User = func(string) (string, bool) { return "451", true }
	look.Group = look.User
	state = Look(l, "", look)
	if !state.UserExists || !state.GroupExists || state.UserID != 451 || state.GroupID != 451 || state.IdentityProblem != "" {
		t.Fatal(state)
	}
}

func TestPrintShowsEveryStepAndNoSecret(t *testing.T) {
	p, _ := InstallPlan(layout("windows"), State{Executable: `C:\me\skalet.exe`, Person: me["windows"]})
	p.Notes = []string{"a note"}
	var out bytes.Buffer
	Print(p, &out)
	text := out.String()
	for _, want := range []string{
		"skalet system install, on windows, as an administrator:",
		`copy C:\me\skalet.exe to C:\Program Files\Skalet\skalet.exe (0755)`,
		"<a random password made for this run, which only Windows keeps>",
		`give skalet the right to log on as a batch job (SeBatchLogonRight)`,
		`C:\WINDOWS\System32\secedit.exe exports the user rights, that line alone gets skalet's SID`,
		"| <Task version=\"1.2\"",
		`make C:\Program Files\Skalet`,
		`C:\WINDOWS\System32\schtasks.exe /Create /TN Skalet /XML C:\ProgramData\Skalet\task.xml /RU skalet /RP ` +
			`<a random password made for this run, which only Windows keeps> /F`,
		`/comment:Skalet's own user, for its service"`,
		"Note: a note",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, password) {
		t.Error("the password's stand-in was printed as it is")
	}
	var none bytes.Buffer
	Print(Plan{Action: "uninstall", Layout: layout("linux")}, &none)
	if !strings.Contains(none.String(), "nothing to do") {
		t.Errorf("an empty plan: %s", none.String())
	}
}

// Apply takes the steps in order; a step that may fail goes on, any other failure stops it, saying the step and how
// to take it where the system refused it; a password reaches the program, never the error.
func TestApplyStopsAtAFailureAndSaysWhy(t *testing.T) {
	steps := []Step{
		{What: "may fail", Command: []string{"/bin/p", "maybe"}, MayFail: true},
		{What: "a user", Command: []string{"/bin/p", "user", password}},
		{What: "a file", Write: &Write{Path: "/x/skalet/f"}},
		{What: "refused", Command: []string{"/bin/p", "refuse"}, Refused: "Run it in Terminal."},
		{What: "never", Remove: "/x/skalet"},
	}
	h := &host{fail: map[string]string{"maybe": "not running", "refuse": "line 1\neDSPermissionError"}}
	var out bytes.Buffer
	err := Apply(Plan{Steps: steps}, h, &out)
	if err == nil || !strings.Contains(err.Error(), "step 4 (refused) failed") ||
		!strings.Contains(err.Error(), "eDSPermissionError") || !strings.Contains(err.Error(), "Run it in Terminal.") {
		t.Fatalf("error: %v", err)
	}
	want := []string{"run /bin/p maybe", "run /bin/p user Stand-in-9!pw", "write /x/skalet/f", "run /bin/p refuse"}
	if strings.Join(h.did, "|") != strings.Join(want, "|") {
		t.Errorf("did %q, want %q", h.did, want)
	}
	if strings.Contains(out.String(), "Stand-in-9") || !strings.Contains(out.String(), "nothing to do") {
		t.Errorf("output: %s", out.String())
	}
	h2 := &host{fail: map[string]string{"user": "The account already exists."}}
	err = Apply(Plan{Steps: steps[1:2]}, h2, &bytes.Buffer{})
	if err == nil || strings.Contains(err.Error(), "Stand-in-9") || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a failing step with a password: %v", err)
	}
}

func TestLookFindsWhatIsThere(t *testing.T) {
	said := map[string]string{
		"/usr/bin/dscl . -read /Users/_skalet UniqueID":        "UniqueID: 470\n",
		"/usr/bin/dscl . -read /Groups/_skalet PrimaryGroupID": "PrimaryGroupID: 470\n",
		"/usr/bin/dscl . -list /Users UniqueID":                "_skalet 470\nme 501\nbroken\n",
		"/usr/bin/dscl . -list /Groups PrimaryGroupID":         "staff 20\n",
	}
	run := func(c []string) (string, error) {
		out, ok := said[strings.Join(c, " ")]
		if !ok {
			return "", errors.New("no")
		}
		return out, nil
	}
	exists := func(p string) bool {
		return p == "/Library/LaunchDaemons/app.skalet.serve.plist" || p == "/sbin/useradd"
	}
	mac := Look(layout("darwin"), "/x/skalet", Lookups{Run: run, Exists: exists})
	if !mac.UserExists || mac.UserID != 470 || mac.GroupID != 470 || !mac.Installed ||
		!mac.UsedIDs[501] || !mac.UsedIDs[20] || mac.Executable != "/x/skalet" {
		t.Errorf("macOS: %+v", mac)
	}
	win := Look(layout("windows"), "", Lookups{Run: func(c []string) (string, error) {
		if c[1] == "user" {
			return "", nil
		}
		return "", errors.New("no task")
	}, Exists: exists})
	if !win.UserExists || win.Installed {
		t.Errorf("Windows: %+v", win)
	}
	record := func(path string) ([]byte, error) {
		if path != "/etc/skalet/own-user.json" {
			return nil, os.ErrNotExist
		}
		return []byte(`{"user":"skalet","uid":"990","group":"skalet","gid":"989"}`), nil
	}
	linux := Look(layout("linux"), "", Lookups{Run: run, Exists: exists, Read: record,
		User: func(string) (string, bool) { return "990", true }, Group: func(string) (string, bool) { return "", false }})
	if !linux.UserExists || linux.GroupExists || linux.UserID != 990 || !linux.Programs["/sbin/useradd"] ||
		linux.Programs["/usr/sbin/useradd"] || linux.Made == nil || linux.Made.UID != "990" {
		t.Errorf("Linux: %+v", linux)
	}
	for _, unread := range [][]byte{[]byte("{"), []byte(`{"uid":"1"}`), make([]byte, madeBytes+1)} {
		if readMade(unread, nil) != nil {
			t.Errorf("a record from %q", unread)
		}
	}
}

func TestStatusReadsTheLauncherSkaletWrote(t *testing.T) {
	l := layout("linux")
	read := func(string) ([]byte, error) {
		return []byte(`{"existing":true,"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","pid":7}` + "\n"), nil
	}
	asked := ""
	st := ReadStatus(l, State{UserExists: true, Installed: true}, read, func(u string) bool { asked = u; return true })
	if !st.Answers || st.Launcher != "http://127.0.0.1:4100" || asked != st.Launcher {
		t.Errorf("status: %+v", st)
	}
	var out bytes.Buffer
	st.Print(&out)
	if !strings.Contains(out.String(), "answering: yes") || !strings.Contains(out.String(), "(skalet): yes") {
		t.Errorf("printed: %s", out.String())
	}
	for _, bad := range []string{`{"existing":true,"skalet":"0.1.0","launcher":"http://192.168.1.2:4100","pid":7}`, "x"} {
		st := ReadStatus(l, State{}, func(string) ([]byte, error) { return []byte(bad), nil }, func(string) bool {
			t.Error("asked an address it should not trust")
			return true
		})
		if st.Problem == "" {
			t.Errorf("%s was taken", bad)
		}
	}
	missing := ReadStatus(l, State{}, func(string) ([]byte, error) { return nil, os.ErrNotExist }, nil)
	out.Reset()
	missing.Print(&out)
	if !strings.Contains(out.String(), "no launcher's address") {
		t.Errorf("missing: %s", out.String())
	}
	if Health("http://127.0.0.1:1") {
		t.Error("nothing listens on port 1, yet it answered")
	}
}

func TestWriteSharedIsWholeAndReadableByAnyone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher")
	if err := WriteShared(path, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := WriteShared(path, []byte("b")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path) // #nosec G304 -- the test's own temporary file
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "b" || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o644) {
		t.Errorf("%q %v", data, info.Mode())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("left beside it: %v", entries)
	}
	if err := WriteShared(filepath.Join(path, "under-a-file"), nil); err == nil {
		t.Error("wrote under a file")
	}
}

// The real host runs only absolute programs, and removes only Skalet's own paths.
func TestMachineRefusesWhatIsNotItsOwn(t *testing.T) {
	m := Machine{}
	if _, err := m.Run([]string{"sh", "-c", "true"}); err == nil {
		t.Error("ran a program by a bare name")
	}
	if _, err := m.Run(nil); err == nil {
		t.Error("ran nothing")
	}
	for _, path := range []string{"/", "/etc", "relative/skalet", `C:\Windows`} {
		if err := m.Remove(path); err == nil {
			t.Errorf("removed %s", path)
		}
	}
	dir := filepath.Join(t.TempDir(), "skalet-test")
	if err := m.MakeDir(filepath.Join(dir, "run")); err != nil {
		t.Fatal(err)
	}
	if err := m.Write(Write{Path: filepath.Join(dir, "task.xml"), Mode: 0o644, Data: []byte("<a/>"), UTF16: true}); err != nil {
		t.Fatal(err)
	}
	from := filepath.Join(dir, "from")
	_ = os.WriteFile(from, []byte("program"), 0o600)
	if err := m.Write(Write{Path: filepath.Join(dir, "copy"), Mode: 0o755, From: from}); err != nil {
		t.Fatal(err)
	}
	if copied, _ := os.ReadFile(filepath.Join(dir, "copy")); string(copied) != "program" { // #nosec G304 -- the test's own temporary file
		t.Errorf("copied %q", copied)
	}
	if err := m.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("not removed")
	}
	if p, err := m.Password(); err != nil || len(p) != passwordChars {
		t.Errorf("password: %d %v", len(p), err)
	}
}

func TestUTF16FileIsWhatTaskSchedulerReads(t *testing.T) {
	got := utf16File([]byte("<é"))
	if !bytes.Equal(got, []byte{0xff, 0xfe, '<', 0, 0xe9, 0}) {
		t.Errorf("% x", got)
	}
}

// Every password has its length and a character of each class Windows' complexity rule asks for.
func TestNewPasswordsMeetWindowsRule(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		p, err := newPassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(p) != passwordChars || !strings.ContainsAny(p, "ABCDEFGHJKLMNPQRSTUVWXYZ") ||
			!strings.ContainsAny(p, "abcdefghijkmnopqrstuvwxyz") || !strings.ContainsAny(p, "23456789") ||
			!strings.ContainsAny(p, "!#%+-=?@^_") {
			t.Fatalf("%q breaks the rule", p)
		}
		seen[p] = true
	}
	if len(seen) < 200 {
		t.Error("a password came twice")
	}
}

// lingering is a Mac whose launchd still finds the Skalet that ran, left more times, after its bootout.
type lingering struct {
	host
	left, printed int
	bootstrapped  bool
}

func (h *lingering) Run(command []string) (string, error) {
	switch command[1] {
	case "print":
		h.printed++
		if h.left > 0 {
			h.left--
			return "", nil
		}
		return "Could not find service", errors.New("exit status 113")
	case "bootstrap":
		h.bootstrapped = true
	}
	return h.host.Run(command)
}

// launchd takes a booted-out Skalet away a moment after bootout returns, and a bootstrap before then fails: install
// waits for it between the two, and stops there, saying so, where launchd never lets it go.
func TestMacInstallWaitsForLaunchdToLetTheSkaletThatRanGo(t *testing.T) {
	defer func(every time.Duration) { goneEvery = every }(goneEvery)
	goneEvery = time.Millisecond
	p, err := InstallPlan(layout("darwin"), State{Executable: "/Users/me/skalet", UsedIDs: map[int]bool{450: true},
		Person: me["darwin"]})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]int{}
	for i, c := range commands(p) {
		at[strings.Join(c, " ")] = i
	}
	bootout, waits := at["/bin/launchctl bootout system/app.skalet.serve"], at["gone /bin/launchctl print system/app.skalet.serve"]
	if waits <= bootout || waits >= at["/bin/launchctl bootstrap system /Library/LaunchDaemons/app.skalet.serve.plist"] {
		t.Fatalf("no wait between the bootout and the bootstrap: %v", at)
	}
	var printed bytes.Buffer
	Print(p, &printed)
	if !strings.Contains(printed.String(), "wait until /bin/launchctl print system/app.skalet.serve finds nothing, 40ms at most") {
		t.Errorf("the wait isn't shown:\n%s", printed.String())
	}
	h := &lingering{left: 2}
	if err := Apply(p, h, io.Discard); err != nil || h.printed != 3 || !h.bootstrapped {
		t.Fatalf("waited %d times, bootstrapped %v: %v", h.printed, h.bootstrapped, err)
	}
	h = &lingering{left: goneTries}
	if err := Apply(p, h, io.Discard); err == nil || !strings.Contains(err.Error(), "still finds it") || h.bootstrapped {
		t.Fatalf("a Skalet launchd never let go was bootstrapped over: %v", err)
	}
}
