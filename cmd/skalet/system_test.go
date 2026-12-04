package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/system"
	"skalet.app/skalet/schemas"
)

// standIn is a computer that notes what it is asked to do and changes nothing.
type standIn struct {
	did   []string
	asked system.Asked // who skalet system was told the owner is
}

func (h *standIn) Run(command []string) (string, error) {
	h.did = append(h.did, strings.Join(command, " "))
	return "", nil
}
func (h *standIn) Write(w system.Write) error { h.did = append(h.did, "write "+w.Path); return nil }
func (h *standIn) MakeDir(path string) error  { h.did = append(h.did, "mkdir "+path); return nil }
func (h *standIn) Remove(path string) error   { h.did = append(h.did, "remove "+path); return nil }
func (h *standIn) Password() (string, error)  { return "Stand-in-9!pw", nil }
func (h *standIn) OwnerToken(t system.OwnerToken) error {
	h.did = append(h.did, "token "+t.Token.Full()+" "+t.Hash.Full())
	return nil
}
func (h *standIn) Folder(p system.Placed) error {
	h.did = append(h.did, "folder "+p.Full())
	return nil
}
func (h *standIn) Discard(p system.Placed) error {
	h.did = append(h.did, "discard "+p.Full())
	return nil
}
func (h *standIn) Record(r system.Record) error { h.did = append(h.did, "record "+r.Path); return nil }
func (h *standIn) Shared(s system.Shared) error {
	h.did = append(h.did, "shared "+s.Under+"/"+s.Name+" "+s.Owner.User)
	return nil
}
func (h *standIn) Claim(c system.Claim) error { h.did = append(h.did, "claim "+c.Path); return nil }
func (h *standIn) BatchLogon(b system.BatchLogon) error {
	h.did = append(h.did, "batch "+b.User)
	return nil
}

// standInSystem points skalet system at a Linux computer that has every program and changes nothing, with an
// administrator's rights or without, for one test.
func standInSystem(t *testing.T, admin bool) *standIn {
	t.Helper()
	h := &standIn{}
	layout, look, host, read, health, was, installed := systemLayout, systemLook, systemHost, systemRead, systemHealth, privileged, systemApps
	t.Cleanup(func() {
		systemLayout, systemLook, systemHost, systemRead, systemHealth, privileged, systemApps = layout, look, host, read, health, was, installed
	})
	systemApps = func(paths.Data) ([]string, error) { return nil, nil }
	systemLayout = func() system.Layout { return system.LayoutFor("linux", func(string) string { return "" }) }
	systemLook = func(l system.Layout, asked system.Asked) system.State {
		h.asked = asked
		return system.Look(l, "/opt/skalet", system.Lookups{
			Run:    func([]string) (string, error) { return "", nil },
			Exists: func(path string) bool { return path != l.Service },
			User:   func(string) (string, bool) { return "", false },
			Group:  func(string) (string, bool) { return "", false },
			Person: func() (system.Person, error) {
				return system.Person{Name: "me", UID: "1000", GID: "1000", Home: "/home/me",
					Account: "/home/me/.config/Skalet"}, nil
			},
		})
	}
	systemHost = h
	systemRead = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	systemHealth = func(string) bool { return false }
	privileged = func() string {
		if admin {
			return "root (its effective user is 0)"
		}
		return ""
	}
	return h
}

func TestSystemInstallAsksForAnAdministratorAndChangesNothingWithout(t *testing.T) {
	h := standInSystem(t, false)
	var out, errs bytes.Buffer
	if code := run([]string{"system", "install"}, &out, &errs); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errs.String(), "run it as an administrator (sudo skalet system install") {
		t.Errorf("said %q", errs.String())
	}
	if len(h.did) != 0 {
		t.Errorf("changed %q", h.did)
	}
}

func TestSystemDryRunPrintsEveryStepAndChangesNothing(t *testing.T) {
	for _, admin := range []bool{false, true} {
		h := standInSystem(t, admin)
		var out, errs bytes.Buffer
		if code := run([]string{"system", "install", "--dry-run"}, &out, &errs); code != 0 {
			t.Fatalf("exit %d: %s", code, errs.String())
		}
		for _, want := range []string{"/usr/sbin/useradd --system", "write /etc/systemd/system/skalet.service (0644)",
			"| ExecStart=/usr/local/lib/skalet/skalet serve --announce /run/skalet/launcher", "systemctl restart"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("no %q in:\n%s", want, out.String())
			}
		}
		if len(h.did) != 0 {
			t.Errorf("a dry run changed %q", h.did)
		}
	}
}

// An install says, before its first step, which installed apps the new Skalet can't read, as each stops once it starts.
func TestSystemInstallWarnsOfTheAppsItStops(t *testing.T) {
	for _, args := range [][]string{{"system", "install", "--dry-run"}, {"system", "install"}} {
		standInSystem(t, true)
		var asked paths.Data
		systemApps = func(data paths.Data) ([]string, error) {
			asked = data
			return []string{"notes 0.3.0 (skalet.json: unrecognized key)"}, nil
		}
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != 0 {
			t.Fatalf("exit %d: %s", code, errs.String())
		}
		said := out.String()
		warning := strings.Index(said, "Warning: this Skalet can't read the installed app notes 0.3.0 (skalet.json: unrecognized key): it stops")
		if warning < 0 || warning > strings.Index(said, "  1. ") || asked != "/var/lib/skalet/data" {
			t.Errorf("%v: no warning ahead of the steps, of the apps in %s:\n%s", args, asked, said)
		}
	}
	standInSystem(t, true)
	systemApps = func(paths.Data) ([]string, error) { return nil, errors.New("permission denied") }
	var out, errs bytes.Buffer
	if code := run([]string{"system", "install", "--dry-run"}, &out, &errs); code != 0 || !strings.Contains(out.String(),
		"Warning: the installed apps couldn't be checked (permission denied)") {
		t.Errorf("an unchecked install said nothing of its apps:\n%s", out.String())
	}
}

func TestSystemInstallAndUninstallAsAnAdministrator(t *testing.T) {
	h := standInSystem(t, true)
	var out, errs bytes.Buffer
	if code := run([]string{"system", "install"}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	// 15 steps, and the setup log an earlier Skalet kept taken away: Skalet keeps none.
	if len(h.did) != 16 || h.did[len(h.did)-1] != "/usr/bin/systemctl restart skalet.service" ||
		!slices.Contains(h.did, "remove /var/log/skalet-setup.log") ||
		!strings.Contains(strings.Join(h.did, "\n"), "token /home/me/.config/Skalet/owner-token") {
		t.Errorf("did %q", h.did)
	}
	if !strings.Contains(out.String(), "127.0.0.1:4100") || !strings.Contains(out.String(), "install it from your browser") {
		t.Fatal(out.String())
	}
	h.did = nil
	out.Reset()
	if code := run([]string{"system", "uninstall", "--purge"}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if len(h.did) == 0 || h.did[len(h.did)-1] != "remove /var/lib/skalet" {
		t.Errorf("uninstall --purge did %q", h.did)
	}
}

func TestSystemStatusAndItsMistakes(t *testing.T) {
	standInSystem(t, false)
	var out, errs bytes.Buffer
	if code := run([]string{"system", "status"}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if !strings.Contains(out.String(), "Skalet's own user (skalet): no") {
		t.Errorf("status: %s", out.String())
	}
	for _, args := range [][]string{{"system"}, {"system", "start"}, {"system", "install", "--purge"},
		{"system", "status", "extra"}} {
		errs.Reset()
		if code := run(args, &out, &errs); code != 1 || !strings.Contains(errs.String(), "skalet system install|") {
			t.Errorf("%q: exit %d, %q", args, code, errs.String())
		}
	}
}

// serve --announce writes the record of a Skalet that runs, for anyone to read.
func TestTheLauncherRecordIsTheStartLineOfASkaletThatRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher")
	var errs bytes.Buffer
	writeLauncher(path, 4100, &errs)
	data, err := os.ReadFile(path) // #nosec G304 -- the test's own temporary file
	if err != nil || errs.Len() != 0 {
		t.Fatalf("%v %s", err, errs.String())
	}
	value, err := schemas.Parse("start", data)
	if err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	record, ok := value.(map[string]any)
	if !ok || record["existing"] != true || record["launcher"] != "http://127.0.0.1:4100" {
		t.Errorf("record: %v", value)
	}
	writeLauncher(filepath.Join(path, "under-a-file"), 4100, &errs)
	if !strings.Contains(errs.String(), "wasn't written") {
		t.Errorf("a failed write said %q", errs.String())
	}
	if announce("", &errs) != nil {
		t.Error("no --announce, yet a hook")
	}
	if announce(path, &errs) == nil {
		t.Error("--announce, and no hook")
	}
}

// On Windows, --dry-run prints the batch logon right given and taken through secedit, and the task registered with
// the run's password as what it is, and touches nothing: no secedit, no password.
func TestSystemDryRunOnWindowsSaysTheRightAndTouchesNothing(t *testing.T) {
	h := standInSystem(t, true)
	systemLayout = func() system.Layout {
		return system.LayoutFor("windows", func(name string) string {
			return map[string]string{"ProgramFiles": `C:\Program Files`, "ProgramData": `C:\ProgramData`,
				"SystemRoot": `C:\WINDOWS`}[name]
		})
	}
	systemLook = func(system.Layout, system.Asked) system.State {
		return system.State{Executable: `C:\me\skalet.exe`, Installed: true, UserExists: true,
			Made: &system.Made{User: "skalet"}, Person: system.Person{Name: "me", Home: `C:\Users\me\AppData\Local`,
				Account: `C:\Users\me\AppData\Local\Skalet`}}
	}
	for action, want := range map[string]string{
		"install":   `give skalet the right to log on as a batch job (SeBatchLogonRight)`,
		"uninstall": `take skalet's SID out of the right to log on as a batch job (SeBatchLogonRight)`,
	} {
		var out, errs bytes.Buffer
		if code := run([]string{"system", action, "--dry-run"}, &out, &errs); code != 0 {
			t.Fatalf("%s: exit %d: %s", action, code, errs.String())
		}
		if !strings.Contains(out.String(), want) || strings.Contains(out.String(), "Stand-in-9") {
			t.Errorf("%s printed:\n%s", action, out.String())
		}
	}
	if len(h.did) != 0 {
		t.Errorf("a dry run did %q", h.did)
	}
}
