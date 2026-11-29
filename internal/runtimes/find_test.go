package runtimes

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
)

// TestFindingFollowsTheCoresOrder puts programs in some of the places and says which one finding takes, as the core's
// findProgram does: where the owner showed Skalet, then the installers' folders, then PATH's absolute entries.
func TestFindingFollowsTheCoresOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the places are macOS's and Linux's")
	}
	cases := []struct {
		name   string
		in     []string // places with a program: chosen, local, homebrew, usr-local, linuxbrew, path1, path2, relative
		folder string   // a place with a folder of the program's name instead
		link   string   // a place with a link to a program elsewhere
		want   string
	}{
		{"PATH alone", []string{"path2"}, "", "", "path2"},
		{"PATH in its order", []string{"path1", "path2"}, "", "", "path1"},
		{"the installers' folders before PATH", []string{"usr-local", "path1"}, "", "", "usr-local"},
		{"Homebrew before /usr/local", []string{"homebrew", "usr-local", "linuxbrew"}, "", "", "homebrew"},
		{"the home's own before the system's", []string{"local", "homebrew"}, "", "", "local"},
		{"the owner's choice first", []string{"chosen", "local"}, "", "", "chosen"},
		{"a folder isn't a program", []string{"homebrew"}, "local", "", "homebrew"},
		{"a link to a program is one", nil, "", "local", "local"},
		{"PATH's relative entries hold nothing", []string{"relative"}, "", "", ""},
		{"nowhere", nil, "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			places := map[string]string{
				"chosen": filepath.Join(root, "chosen", "claude"), "local": filepath.Join(root, "home", ".local", "bin", "claude"),
				"homebrew": filepath.Join(root, "homebrew", "claude"), "usr-local": filepath.Join(root, "usr-local", "claude"),
				"linuxbrew": filepath.Join(root, "linuxbrew", "claude"), "path1": filepath.Join(root, "path1", "claude"),
				"path2": filepath.Join(root, "path2", "claude"), "relative": filepath.Join(root, "relative", "claude"),
			}
			account := paths.Account(filepath.Join(root, "account"))
			h := New(Options{Account: account})
			h.home = func() string { return filepath.Join(root, "home") }
			h.bins = []string{filepath.Join(root, "homebrew"), filepath.Join(root, "usr-local"), filepath.Join(root, "linuxbrew")}
			t.Setenv("PATH", strings.Join([]string{"relative", filepath.Join(root, "path1"), filepath.Join(root, "path2")},
				string(os.PathListSeparator)))
			for _, place := range c.in {
				write(t, places[place], "#!/bin/sh\n")
			}
			if c.folder != "" {
				if err := os.MkdirAll(places[c.folder], 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if c.link != "" {
				target := filepath.Join(root, "elsewhere", "claude-2.1.0")
				write(t, target, "#!/bin/sh\n")
				if err := os.MkdirAll(filepath.Dir(places[c.link]), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, places[c.link]); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(account.Programs()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(account.Programs(), []byte(`{"claude":"`+places["chosen"]+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			found, chosen := h.find(ClaudeCode)
			if found != places[c.want] || chosen != (c.want == "chosen") {
				t.Fatalf("found %q (chosen %v), want %s", found, chosen, c.want)
			}
		})
	}
}

func TestPagesAndCodesInWhatARuntimeSays(t *testing.T) {
	// #nosec G101 -- a page with a password in it, which Skalet must refuse
	pages := map[string]string{
		"Open https://claude.ai/oauth/authorize?a=1 to sign in\n":        "https://claude.ai/oauth/authorize?a=1",
		"\x1b]8;;https://claude.ai/x?y=1\x07here\x1b]8;;\x07":            "https://claude.ai/x?y=1",
		"Go to https://auth.openai.com/codex/device":                     "", // still on its way
		"(https://example.com/a) and more":                               "https://example.com/a",
		"https://user:pw@evil.example/ then https://good.example/page\n": "https://good.example/page",
		"http://localhost:1455/ only\n":                                  "",
	}
	for said, want := range pages {
		if got := pageIn(said); got != want {
			t.Errorf("pageIn(%q) = %q, want %q", said, got, want)
		}
	}
	said := "2. Enter this one-time code \x1b[90m(expires in 15 minutes)\x1b[0m\n   \x1b[94mWXYZ-98765\x1b[0m\n\n"
	if m := Codex.userCode.FindStringSubmatch(stripVT(said)); len(m) < 2 || m[1] != "WXYZ-98765" {
		t.Fatal(m)
	}
	if got := lastLine([]byte("first\n\x1b[31mError: it went wrong\x1b[0m\n\n")); got != "Error: it went wrong" {
		t.Fatal(got)
	}
}
