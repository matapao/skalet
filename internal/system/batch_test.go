package system

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// rights is an export of the user rights as secedit writes it: UTF-16 after a byte order mark, its lines ended by CRLF.
func rights(lines ...string) []byte { return utf16File([]byte(strings.Join(lines, "\r\n"))) }

var exported = []string{
	"[Unicode]", "Unicode=yes",
	"[Privilege Rights]",
	"SeBatchLogonRight = *S-1-5-32-544,*S-1-5-32-551",
	"SeServiceLogonRight = *S-1-5-80-0",
	"[Version]", `signature="$CHICAGO$"`, "Revision=1", "",
}

const sid = "S-1-5-21-1-2-3-1003"

func text(t *testing.T, inf []byte) string {
	t.Helper()
	s, err := infText(inf)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The batch logon right gets the SID added once, or taken out, on its own line alone: every other line as it was, the
// file still UTF-16 with its CRLFs, as secedit reads it.
func TestWithBatchRightChangesThatLineAlone(t *testing.T) {
	added, changed, err := withBatchRight(rights(exported...), sid, true)
	if err != nil || !changed {
		t.Fatalf("add: %v %v", changed, err)
	}
	want := strings.Join(exported, "\r\n")
	want = strings.Replace(want, "*S-1-5-32-551", "*S-1-5-32-551,*"+sid, 1)
	if got := text(t, added); got != want {
		t.Errorf("added:\n%q\nwant\n%q", got, want)
	}
	if !bytes.HasPrefix(added, []byte{0xff, 0xfe}) {
		t.Error("not UTF-16 with its byte order mark")
	}
	if _, again, _ := withBatchRight(added, sid, true); again {
		t.Error("a SID already there was added again")
	}
	if _, again, _ := withBatchRight(added, strings.ToLower(sid), true); again {
		t.Error("the same SID in other letters was added again")
	}
	removed, changed, err := withBatchRight(added, sid, false)
	if err != nil || !changed || text(t, removed) != strings.Join(exported, "\r\n") {
		t.Errorf("removed %v %v:\n%q", changed, err, text(t, removed))
	}
	if _, again, _ := withBatchRight(removed, sid, false); again {
		t.Error("a SID not there was taken out")
	}
}

// Where the right has no line, granting adds it under the privilege rights, and taking it away is nothing to do; with
// no such section at all, granting adds both. A UTF-8 file with LF line ends keeps them.
func TestWithBatchRightWithoutItsLine(t *testing.T) {
	without := []string{"[Unicode]", "Unicode=yes", "[Privilege Rights]", "SeServiceLogonRight = *S-1-5-80-0", ""}
	added, changed, err := withBatchRight(rights(without...), sid, true)
	if err != nil || !changed ||
		text(t, added) != strings.Join([]string{"[Unicode]", "Unicode=yes", "[Privilege Rights]",
			"SeBatchLogonRight = *" + sid, "SeServiceLogonRight = *S-1-5-80-0", ""}, "\r\n") {
		t.Errorf("added %v %v:\n%q", changed, err, text(t, added))
	}
	if _, again, _ := withBatchRight(rights(without...), sid, false); again {
		t.Error("taking a right with no line changed the file")
	}
	bare, changed, _ := withBatchRight([]byte("[Unicode]\nUnicode=yes\n"), sid, true)
	if !changed || text(t, bare) != "[Unicode]\nUnicode=yes\n\n[Privilege Rights]\nSeBatchLogonRight = *"+sid {
		t.Errorf("no section: %q", text(t, bare))
	}
	if _, _, err := withBatchRight([]byte{0xff, 0xfe, 'a'}, sid, true); err == nil {
		t.Error("a UTF-16 file cut inside a character was read")
	}
	if got, _ := infText([]byte{0xef, 0xbb, 0xbf, 'o', 'k'}); got != "ok" {
		t.Errorf("UTF-8 with its mark: %q", got)
	}
}

// batchLogon exports the rights, configures them again only when the line changed, from a private folder it removes,
// and stops on a SID secedit wouldn't write or a user that isn't there to give the right.
func TestBatchLogonExportsChangesAndConfigures(t *testing.T) {
	var ran [][]string
	configured := ""
	folder := ""
	run := func(command []string) (string, error) {
		ran = append(ran, command)
		cfg := command[slices.Index(command, "/cfg")+1]
		folder = filepath.Dir(cfg)
		switch command[1] {
		case "/export":
			return "", os.WriteFile(cfg, rights(exported...), 0o600)
		case "/configure":
			data, err := os.ReadFile(cfg) // #nosec G304 -- the step's own file, in the test
			configured = string(data)
			return "", err
		}
		return "", errors.New("unknown")
	}
	found := func(string) (string, error) { return sid, nil }
	b := BatchLogon{User: "skalet", Grant: true, System32: `C:\Windows\System32`}
	if err := batchLogon(b, run, found); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 2 || ran[0][0] != `C:\Windows\System32\secedit.exe` || ran[0][1] != "/export" ||
		ran[1][1] != "/configure" || ran[1][slices.Index(ran[1], "/areas")+1] != "USER_RIGHTS" {
		t.Errorf("ran %q", ran)
	}
	if !strings.Contains(configured, string(utf16File([]byte("*" + sid))[2:])) {
		t.Error("the configured rights don't name the SID")
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("the private folder %s was left", folder)
	}
	// Already there: exported, nothing to configure.
	ran = nil
	exported2 := append([]string(nil), exported...)
	exported2[3] += ",*" + sid
	run2 := func(command []string) (string, error) {
		ran = append(ran, command)
		return "", os.WriteFile(command[slices.Index(command, "/cfg")+1], rights(exported2...), 0o600)
	}
	if err := batchLogon(b, run2, found); err != nil || len(ran) != 1 {
		t.Errorf("a right already there: %v %q", err, ran)
	}
	missing := func(string) (string, error) { return "", errors.New("unknown user") }
	if err := batchLogon(BatchLogon{User: "skalet"}, run, missing); err != nil {
		t.Errorf("taking the right of a user that's gone: %v", err)
	}
	if err := batchLogon(b, run, missing); err == nil || !strings.Contains(err.Error(), "isn't there") {
		t.Errorf("giving a user that's gone the right: %v", err)
	}
	odd := func(string) (string, error) { return "S-1-5-21\nSeDebugPrivilege = *S-1-1-0", nil }
	if err := batchLogon(b, run, odd); err == nil {
		t.Error("a SID that would add a line was taken")
	}
	failing := func(command []string) (string, error) {
		return "line 1\nAccess is denied.", errors.New("exit status 1")
	}
	if err := batchLogon(b, failing, found); err == nil || !strings.Contains(err.Error(), "Access is denied.") ||
		!strings.Contains(err.Error(), "secedit.exe /export") {
		t.Errorf("secedit failing: %v", err)
	}
}

// A run asks for its password once: the user and the task get the same one, and the output never shows it.
func TestApplyMakesOnePasswordForTheRun(t *testing.T) {
	h := &countingHost{}
	steps := []Step{
		{What: "the user", Command: []string{`C:\W\net.exe`, "user", "skalet", password}},
		{What: "the task", Command: []string{`C:\W\schtasks.exe`, "/Create", "/RU", "skalet", "/RP", password}},
	}
	var out bytes.Buffer
	if err := Apply(Plan{Steps: steps}, h, &out); err != nil {
		t.Fatal(err)
	}
	if h.made != 1 || h.did[0][3] != "pw-1" || h.did[1][5] != "pw-1" {
		t.Errorf("made %d passwords, ran %q", h.made, h.did)
	}
	if strings.Contains(out.String(), "pw-1") {
		t.Errorf("the password was said: %s", out.String())
	}
	again := &countingHost{}
	_ = Apply(Plan{Steps: steps}, again, &bytes.Buffer{})
	if again.did[0][3] != "pw-1" || again.made != 1 {
		t.Errorf("a second run: %q", again.did)
	}
}

// countingHost makes a new password each time it is asked, and notes each command as it was run.
type countingHost struct {
	host
	made int
	did  [][]string
}

func (h *countingHost) Password() (string, error) {
	h.made++
	return "pw-" + strconv.Itoa(h.made), nil
}
func (h *countingHost) Run(command []string) (string, error) {
	h.did = append(h.did, command)
	return "", nil
}
