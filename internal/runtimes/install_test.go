package runtimes

import (
	"slices"
	"strings"
	"testing"
)

func TestTheInstallersAreTheMakersOwnCommands(t *testing.T) {
	for _, c := range []struct {
		d       *Driver
		goos    string
		command []string
	}{
		{ClaudeCode, "darwin", []string{"/bin/bash", "-c", "curl -fsSL https://claude.ai/install.sh | bash"}},
		{ClaudeCode, "linux", []string{"/bin/bash", "-c", "curl -fsSL https://claude.ai/install.sh | bash"}},
		{Codex, "darwin", []string{"/bin/sh", "-c", "curl -fsSL https://chatgpt.com/codex/install.sh | sh"}},
		{Codex, "linux", []string{"/bin/sh", "-c", "curl -fsSL https://chatgpt.com/codex/install.sh | sh"}},
		{ClaudeCode, "windows", []string{`D:\Win\System32\WindowsPowerShell\v1.0\powershell.exe`, "-NoProfile",
			"-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", "irm https://claude.ai/install.ps1 | iex"}},
		{Codex, "windows", []string{`D:\Win\System32\WindowsPowerShell\v1.0\powershell.exe`, "-NoProfile",
			"-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", "irm https://chatgpt.com/codex/install.ps1 | iex"}},
	} {
		got, err := installCommand(c.d, c.goos, `D:\Win\`)
		if err != nil || !slices.Equal(got, c.command) {
			t.Errorf("%s on %s: %q %v", c.d.Name, c.goos, got, err)
		}
		if !installable(c.goos) {
			t.Errorf("%s has an installer", c.goos)
		}
	}
	if _, err := installCommand(Codex, "freebsd", ""); err == nil || installable("freebsd") ||
		err.Error() != "OpenAI publishes no installer of Codex for this system" {
		t.Fatal("an installer for a system its maker has none for:", err)
	}
	if ClaudeCode.installer.maker != "Anthropic" || Codex.installer.maker != "OpenAI" {
		t.Fatal("the makers:", ClaudeCode.installer.maker, Codex.installer.maker)
	}
}

func TestAnInstallerGetsNoSignInAndNothingOfSkalets(t *testing.T) {
	given := map[string]string{"ANTHROPIC_API_KEY": "sk-x", "OPENAI_API_KEY": "sk-y", "CLAUDE_CODE_OAUTH_TOKEN": "t",
		"CODEX_HOME": "/c", "CLAUDE_CONFIG_DIR": "/d", "SKALET_DATA": "/data", "SKALET_INFERENCE_KEY_AB": "k",
		"LANG": "nb_NO.UTF-8", "TMPDIR": "/tmp/me/", "PATH": "/Users/me/bin:/usr/bin", "HOME": "/Users/me",
		"SystemRoot": `C:\Windows`, "USERPROFILE": `C:\Users\skalet`, "LOCALAPPDATA": `C:\Users\skalet\AppData\Local`}
	getenv := func(name string) string { return given[name] }
	names := func(env []string) map[string]string {
		got := map[string]string{}
		for _, pair := range env {
			name, value, _ := strings.Cut(pair, "=")
			got[name] = value
		}
		return got
	}
	unix := names(installEnv("linux", "/var/lib/skalet", "skalet", getenv))
	want := map[string]string{"HOME": "/var/lib/skalet", "PATH": unixPath, "USER": "skalet", "LOGNAME": "skalet",
		"LANG": "nb_NO.UTF-8", "TMPDIR": "/tmp/me/"}
	if len(unix) != len(want) {
		t.Fatal(unix)
	}
	for name, value := range want {
		if unix[name] != value {
			t.Errorf("%s=%q, want %q", name, unix[name], value)
		}
	}
	if lang := names(installEnv("darwin", "/h", "_skalet", func(string) string { return "" }))["LANG"]; lang != "en_US.UTF-8" {
		t.Fatal("no LANG of Skalet's own:", lang)
	}
	windows := names(installEnv("windows", "", "", getenv))
	for _, d := range Drivers {
		for _, name := range append(slices.Clone(d.ownSignIn), d.folderVar) {
			if _, ok := unix[name]; ok {
				t.Errorf("%s reaches an installer", name)
			}
			if _, ok := windows[name]; ok {
				t.Errorf("%s reaches an installer on Windows", name)
			}
		}
	}
	for name := range windows {
		if strings.HasPrefix(name, "SKALET_") || name == "HOME" {
			t.Errorf("%s reaches an installer on Windows", name)
		}
	}
	if windows["USERPROFILE"] != `C:\Users\skalet` || windows["LOCALAPPDATA"] != `C:\Users\skalet\AppData\Local` ||
		windows["PATH"] != `C:\Windows\System32;C:\Windows;C:\Windows\System32\Wbem;C:\Windows\System32\WindowsPowerShell\v1.0` {
		t.Fatal(windows)
	}
}

func TestWhatAnInstallerSaidIsShownAsATerminalWould(t *testing.T) {
	said := []byte("\x1b[32mDownloading\x1b[0m\n 10%\r 50%\r100%\r\n\n\xffbad byte\nline 4\nline 5\n")
	if got := shownLines(said, 3); got != "bad byte\nline 4\nline 5" {
		t.Fatalf("%q", got)
	}
	if got := shownLines(said, 12); got != "Downloading\n100%\nbad byte\nline 4\nline 5" {
		t.Fatalf("%q", got)
	}
	if got := shownLines(nil, 12); got != "" {
		t.Fatalf("%q", got)
	}
}
