package system

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
)

func TestThePersonIsWhoSudoRanInstallFor(t *testing.T) {
	env := map[string]string{"SUDO_USER": "me", "SUDO_UID": "501", "SUDO_GID": "20"}
	home := func(name string) (string, error) { return "/Users/" + name, nil }
	never := func() (string, string, string, error) { return "", "", "", errors.New("not asked") }
	p, err := FindPerson("darwin", func(k string) string { return env[k] }, home, never)
	want := Person{Name: "me", UID: "501", GID: "20", Home: "/Users/me",
		Account: "/Users/me/Library/Application Support/Skalet"}
	if err != nil || p != want {
		t.Fatalf("macOS: %+v %v", p, err)
	}
	if p.Token() != want.Account+"/owner-token" {
		t.Fatalf("the token's file: %s", p.Token())
	}
	p, err = FindPerson("linux", func(k string) string { return env[k] }, func(string) (string, error) {
		return "/home/me", nil
	}, never)
	if err != nil || p.Account != "/home/me/.config/Skalet" {
		t.Fatalf("Linux: %+v %v", p, err)
	}
	// Without sudo, as in --dry-run: this process's own user.
	p, err = FindPerson("linux", func(string) string { return "" }, func(string) (string, error) { return "/home/you", nil },
		func() (string, string, string, error) { return "you", "1001", "1001", nil })
	if err != nil || p.Name != "you" || p.UID != "1001" {
		t.Fatalf("without sudo: %+v %v", p, err)
	}
	if _, err := FindPerson("linux", func(string) string { return "" }, home,
		func() (string, string, string, error) { return "root", "0", "0", nil }); err == nil ||
		!strings.Contains(err.Error(), "never as root alone") {
		t.Fatalf("root alone: %v", err)
	}
	if _, err := FindPerson("linux", func(k string) string { return env[k] },
		func(string) (string, error) { return "", errors.New("unknown") }, never); err == nil {
		t.Fatal("a person with no known home")
	}
}

func TestOnWindowsThePersonIsThisProcesssUser(t *testing.T) {
	env := map[string]string{"LOCALAPPDATA": `C:\Users\me\AppData\Local\`, "USERNAME": "me"}
	p, err := FindPerson("windows", func(k string) string { return env[k] }, nil, nil)
	if err != nil || p.Account != `C:\Users\me\AppData\Local\Skalet` || p.Token() != p.Account+`\owner-token` ||
		p.placed(owner.TokenFile).Full() != p.Token() {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := FindPerson("windows", func(string) string { return "" }, nil, nil); err == nil {
		t.Fatal("no LOCALAPPDATA, and no refusal")
	}
}

// The owner's token is made before Skalet's service first starts, on every system, as the service runs only with
// its hash there; each file goes to its owner, and --dry-run says where without any token to print.
func TestInstallMakesTheOwnersTokenBeforeTheServiceStarts(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		l := layout(goos)
		s := State{Executable: "/elsewhere/skalet", Person: me[goos], UsedIDs: map[int]bool{}}
		if goos == "linux" {
			s = linuxHere(s)
		}
		p, err := InstallPlan(l, s)
		if err != nil {
			t.Fatal(goos, err)
		}
		token, service := -1, -1
		for i, step := range p.Steps {
			if step.Owner != nil {
				token = i
				if step.Owner.Token.Full() != me[goos].Token() || step.Owner.Hash.Full() != l.OwnerHash {
					t.Errorf("%s: the token step %+v", goos, step.Owner)
				}
			}
			if step.Write != nil && step.Write.Path == l.Service {
				service = i
			}
		}
		if token < 0 || service < 0 || token > service {
			t.Errorf("%s: the token at step %d, the service written at %d", goos, token, service)
		}
		var printed bytes.Buffer
		Print(p, &printed)
		if !strings.Contains(printed.String(), "write a new random token to "+me[goos].Token()+" (0600)") {
			t.Errorf("%s: --dry-run says nothing of the token:\n%s", goos, printed.String())
		}
	}
	// Each file is given its owner as it is placed, from the folder above it: no step changes an owner by path.
	for goos, owners := range map[string][2]Owner{
		"darwin": {{"501", "20"}, {"450", "450"}},
		"linux":  {{"1000", "1000"}, {"skalet", "skalet"}},
	} {
		s := State{Person: me[goos], UsedIDs: map[int]bool{}}
		if goos == "linux" {
			s = linuxHere(s)
		}
		p := must(InstallPlan(layout(goos), s))
		for _, step := range p.Steps {
			if step.Owner != nil && (step.Owner.Token.Owner != owners[0] || step.Owner.Hash.Owner != owners[1] ||
				step.Owner.Token.Under != me[goos].Home) {
				t.Errorf("%s: the token step %+v", goos, step.Owner)
			}
			if strings.Contains(strings.Join(step.Command, " "), "chown") ||
				strings.Contains(strings.Join(step.Command, " "), me[goos].Home) {
				t.Errorf("%s: a command changes the person's or Skalet's files by path: %q", goos, step.Command)
			}
		}
	}
	if _, err := InstallPlan(layout("darwin"), State{}); err == nil {
		t.Error("an install that doesn't know who installs")
	}
	if _, err := InstallPlan(layout("linux"), State{PersonProblem: "root alone"}); err == nil ||
		err.Error() != "root alone" {
		t.Errorf("an install whose person couldn't be found: %v", err)
	}
}

func TestUninstallTakesTheTokenAndItsHashAway(t *testing.T) {
	gone := commands(darwinUninstall(layout("darwin"), State{Person: me["darwin"]}, false))
	joined := strings.Join(flatten(gone), "\n")
	for _, want := range []string{"discard /Library/Application Support/Skalet/account/owner-token.sha256",
		"discard /Users/me/Library/Application Support/Skalet/owner-token"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no %q in\n%s", want, joined)
		}
	}
}

// The machine makes a token, places it in the person's file and only its hash in Skalet's, each private and its
// owner's (here, whoever runs the test: changing an owner to another takes an administrator).
func TestTheMachineWritesTheTokenAndOnlyItsHash(t *testing.T) {
	dir := t.TempDir()
	me := self()
	step := OwnerToken{Token: Placed{Under: dir, Path: ".config/Skalet/" + owner.TokenFile, Owner: me},
		Hash: Placed{Under: dir, Path: owner.HashFile, Owner: me}}
	if err := (Machine{}).OwnerToken(step); err != nil {
		t.Fatal(err)
	}
	tokenFile, hashFile := filepath.Join(dir, ".config", "Skalet", owner.TokenFile), filepath.Join(dir, owner.HashFile)
	token := owner.ReadToken(filepath.Dir(tokenFile))
	hash, err := os.ReadFile(hashFile) // #nosec G304 -- the test's own temporary file
	if err != nil || token == "" || strings.TrimSpace(string(hash)) != owner.HashOf(token) ||
		strings.Contains(string(hash), token) {
		t.Fatalf("token %q, hash %q, %v", token, hash, err)
	}
	for _, path := range []string{tokenFile, hashFile} {
		if runtime.GOOS == "windows" {
			break // a file's mode isn't Windows' way: its folder's rights are
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", path, info.Mode())
		}
	}
}

func must(p Plan, err error) Plan {
	if err != nil {
		panic(err)
	}
	return p
}

func flatten(commands [][]string) []string {
	out := make([]string, len(commands))
	for i, c := range commands {
		out[i] = strings.Join(c, " ")
	}
	return out
}
