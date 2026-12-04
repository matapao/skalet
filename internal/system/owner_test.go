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

// accountsOf are a computer's accounts by name: "me" (501, 20) and "you" (1001, 1001), at home in /Users.
func accountsOf(current func() (string, string, string, error)) Accounts {
	ids := map[string][2]string{"me": {"501", "20"}, "you": {"1001", "1001"}}
	return Accounts{
		IDs: func(name string) (string, string, error) {
			if id, ok := ids[name]; ok {
				return id[0], id[1], nil
			}
			return "", "", errors.New("unknown")
		},
		Name: func(uid string) (string, error) {
			for name, id := range ids {
				if id[0] == uid {
					return name, nil
				}
			}
			return "", errors.New("unknown")
		},
		Home:    func(name string) (string, error) { return "/Users/" + name, nil },
		Current: current,
	}
}

// tokenFile is the owner's token file in the person's account folder.
func tokenFile(p Person) string { return join(p.Account, owner.TokenFile) }

func never() (string, string, string, error) { return "", "", "", errors.New("not asked") }

func TestThePersonIsWhoSudoRanInstallFor(t *testing.T) {
	env := map[string]string{"SUDO_USER": "me", "SUDO_UID": "501", "SUDO_GID": "20"}
	a := accountsOf(never)
	p, err := FindPerson("darwin", Asked{}, func(k string) string { return env[k] }, a)
	want := Person{Name: "me", UID: "501", GID: "20", Home: "/Users/me",
		Account: "/Users/me/Library/Application Support/Skalet"}
	if err != nil || p != want {
		t.Fatalf("macOS: %+v %v", p, err)
	}
	if tokenFile(p) != want.Account+"/owner-token" {
		t.Fatalf("the token's file: %s", tokenFile(p))
	}
	linux := a
	linux.Home = func(string) (string, error) { return "/home/me", nil }
	p, err = FindPerson("linux", Asked{}, func(k string) string { return env[k] }, linux)
	if err != nil || p.Account != "/home/me/.config/Skalet" {
		t.Fatalf("Linux: %+v %v", p, err)
	}
	// Without sudo, as in --dry-run: this process's own user.
	p, err = FindPerson("linux", Asked{}, func(string) string { return "" },
		accountsOf(func() (string, string, string, error) { return "you", "1001", "1001", nil }))
	if err != nil || p.Name != "you" || p.UID != "1001" {
		t.Fatalf("without sudo: %+v %v", p, err)
	}
	if _, err := FindPerson("linux", Asked{}, func(string) string { return "" },
		accountsOf(func() (string, string, string, error) { return "root", "0", "0", nil })); err == nil ||
		!strings.Contains(err.Error(), "never to root") {
		t.Fatalf("root alone: %v", err)
	}
	unknown := a
	unknown.Home = func(string) (string, error) { return "", errors.New("unknown") }
	if _, err := FindPerson("linux", Asked{}, func(k string) string { return env[k] }, unknown); err == nil {
		t.Fatal("a person with no known home")
	}
}

// --owner names the person whatever ran install (macOS's Installer runs its script as root, with no sudo); pkexec's
// PKEXEC_UID names them by uid where sudo didn't.
func TestTheOwnerAskedForAndPkexecsPerson(t *testing.T) {
	asRoot := accountsOf(func() (string, string, string, error) { return "root", "0", "0", nil })
	sudo := map[string]string{"SUDO_USER": "me", "SUDO_UID": "501", "SUDO_GID": "20"}
	p, err := FindPerson("darwin", Asked{Name: "you"}, func(k string) string { return sudo[k] }, asRoot)
	if err != nil || p.Name != "you" || p.UID != "1001" || p.GID != "1001" || p.Home != "/Users/you" {
		t.Fatalf("--owner you: %+v %v", p, err)
	}
	pkexec := map[string]string{"PKEXEC_UID": "501"}
	p, err = FindPerson("linux", Asked{}, func(k string) string { return pkexec[k] }, asRoot)
	if err != nil || p.Name != "me" || p.UID != "501" || p.GID != "20" {
		t.Fatalf("pkexec: %+v %v", p, err)
	}
	for _, c := range []struct {
		asked Asked
		env   map[string]string
		says  string
	}{
		{Asked{Name: "nobody"}, nil, "no such user"},
		{Asked{Name: "../Groups/admin"}, nil, "isn't a login name"},
		{Asked{Name: "-x"}, nil, "isn't a login name"},
		{Asked{Name: "me", Local: "/x"}, nil, "--owner-local is for Windows"},
		{Asked{}, map[string]string{"PKEXEC_UID": "7"}, "isn't known"},
		{Asked{}, map[string]string{"PKEXEC_UID": "0"}, "isn't known"},
	} {
		_, err := FindPerson("linux", c.asked, func(k string) string { return c.env[k] }, asRoot)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v %v: %v", c.asked, c.env, err)
		}
	}
	root := asRoot
	root.IDs = func(string) (string, string, error) { return "0", "0", nil }
	if _, err := FindPerson("linux", Asked{Name: "root"}, func(string) string { return "" }, root); err == nil ||
		!strings.Contains(err.Error(), "never to root") {
		t.Errorf("--owner root: %v", err)
	}
}

func TestOnWindowsThePersonIsThisProcesssUserOrTheOneAskedFor(t *testing.T) {
	env := map[string]string{"LOCALAPPDATA": `C:\Users\me\AppData\Local\`, "USERNAME": "me"}
	p, err := FindPerson("windows", Asked{}, func(k string) string { return env[k] }, Accounts{})
	if err != nil || p.Account != `C:\Users\me\AppData\Local\Skalet` || tokenFile(p) != p.Account+`\owner-token` ||
		p.placed(owner.TokenFile).Full() != tokenFile(p) {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := FindPerson("windows", Asked{}, func(string) string { return "" }, Accounts{}); err == nil {
		t.Fatal("no LOCALAPPDATA, and no refusal")
	}
	// An administrator's elevation: the environment is theirs, the owner the person who asked.
	p, err = FindPerson("windows", Asked{Name: "Ann Lee", Local: `D:\Profiles\ann\AppData\Local`},
		func(k string) string { return env[k] }, Accounts{})
	if err != nil || p.Name != "Ann Lee" || p.Account != `D:\Profiles\ann\AppData\Local\Skalet` {
		t.Fatalf("asked: %+v %v", p, err)
	}
	for _, asked := range []Asked{{Name: "ann"}, {Local: `C:\x`}, {Name: "ann", Local: "relative"},
		{Name: "ann", Local: "/c/x"}, {Name: "a|b", Local: `C:\x`}} {
		if _, err := FindPerson("windows", asked, func(k string) string { return env[k] }, Accounts{}); err == nil {
			t.Errorf("%+v taken", asked)
		}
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
				if step.Owner.Token.Full() != tokenFile(me[goos]) || step.Owner.Hash.Full() != l.OwnerHash {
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
		if !strings.Contains(printed.String(), "write a new random token to "+tokenFile(me[goos])+" (0600)") {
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
	if err := (Machine{}).OwnerToken(step); err != nil || owner.ReadToken(filepath.Dir(tokenFile)) != token {
		t.Fatal("a repair lost the existing owner's browser authorizations", err)
	}
	if err := os.WriteFile(hashFile, []byte(owner.HashOf("different")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (Machine{}).OwnerToken(step); err != nil || owner.ReadToken(filepath.Dir(tokenFile)) == token {
		t.Fatal("a mismatched credential survived reinstall", err)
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
