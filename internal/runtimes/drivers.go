// Package runtimes keeps the owner signed in to the agent runtimes on this device, Claude Code and Codex: the programs
// that run, schedule and control agents. Each runtime has a driver: what Skalet knows of finding its program, checking
// its version and its sign-in, running its own sign-in, and naming its program to the task runner
// (internal/tasksandbox), which runs the turns of the apps whose manifest asks for it. This package configures nothing
// in a runtime: the task runner sets up each turn.
package runtimes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"

	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/paths"
)

// Driver is what Skalet knows of one runtime.
type Driver struct {
	ID      string // as a manifest's runtimes name it
	Program string // its program's name
	Name    string
	Install string // where its maker says how to install it, which the launcher links while it is missing

	installer installer // its maker's own installer, which the launcher offers while it is missing

	version   *regexp.Regexp             // what its --version says
	folder    func(paths.Account) string // its folder in the account folder
	folderVar string                     // the variable that names that folder to it
	ready     func(folder string) error  // what its folder needs before it runs, beyond being private
	ownSignIn []string                   // variables that would win over its own sign-in, or send it elsewhere
	status    []string                   // asks it whether it is signed in
	signedIn  func(out []byte, err error) *bool
	signIn    []string       // its own sign-in, with a browser on this device
	elsewhere []string       // its sign-in from another device, with a one-time code; none for Claude Code
	userCode  *regexp.Regexp // where it shows that code
	takesCode bool           // its page shows a code that goes back to its input
}

// ClaudeCode is Anthropic's runtime, signed in with a Claude account.
var ClaudeCode = &Driver{ID: "claude-code", Program: "claude", Name: "Claude Code",
	Install: "https://github.com/anthropics/claude-code",
	// Anthropic's documented install (code.claude.com/docs/en/setup): into the home's .local/bin, where find looks first.
	installer: installer{maker: "Anthropic", unix: "curl -fsSL https://claude.ai/install.sh | bash", shell: "/bin/bash",
		windows: "irm https://claude.ai/install.ps1 | iex"},
	version: regexp.MustCompile(`(?i)\(Claude Code\)`),
	folder:  paths.Account.Claude, folderVar: "CLAUDE_CONFIG_DIR",
	ready: func(string) error { return nil },
	// A key or token in Skalet's environment would win over its own sign-in, and an endpoint in it would get the
	// sign-in.
	ownSignIn: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_OAUTH_TOKEN",
		"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"},
	status: []string{"auth", "status", "--json"}, signedIn: loggedIn,
	signIn: []string{"auth", "login", "--claudeai"}, takesCode: true}

// Codex is OpenAI's runtime, signed in with a ChatGPT account.
var Codex = &Driver{ID: "codex", Program: "codex", Name: "Codex",
	Install: "https://github.com/openai/codex",
	// OpenAI's documented install (its README): a link in the home's .local/bin to the release of its package it keeps in
	// .codex/packages/standalone, and on Windows into LOCALAPPDATA's Programs\OpenAI\Codex\bin, each where find looks
	// first.
	installer: installer{maker: "OpenAI", unix: "curl -fsSL https://chatgpt.com/codex/install.sh | sh", shell: "/bin/sh",
		windows: "irm https://chatgpt.com/codex/install.ps1 | iex"},
	version: regexp.MustCompile(`(?im)^codex(-cli)?\s+\d`),
	folder:  paths.Account.Codex, folderVar: "CODEX_HOME",
	ready: codexConfig,
	// As Claude Code's: a key, a token or an endpoint in Skalet's environment.
	ownSignIn: []string{"OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN", "OPENAI_BASE_URL"},
	status:    []string{"login", "status"}, signedIn: exitedZero,
	signIn: []string{"login"}, elsewhere: []string{"login", "--device-auth"},
	// Its one-time code: alone on the line after the one that says so.
	userCode: regexp.MustCompile(`(?i)one-time code\b[^\n]*\n[ \t]*([A-Z0-9]+(?:-[A-Z0-9]+)*)[ \t]*\n`)}

// Drivers are the runtimes Skalet knows, as manifests name them.
var Drivers = []*Driver{ClaudeCode, Codex}

// Find is the driver of the runtime a manifest names, or nil.
func Find(id string) *Driver {
	for _, d := range Drivers {
		if d.ID == id {
			return d
		}
	}
	return nil
}

// loggedIn reads `claude auth status --json`, at any exit code: its loggedIn, or nothing known.
func loggedIn(out []byte, _ error) *bool {
	var status struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(out, &status) != nil {
		return nil
	}
	return status.LoggedIn
}

// exitedZero reads `codex login status`: signed in when it ends well.
func exitedZero(_ []byte, err error) *bool {
	yes := err == nil
	return &yes
}

// CodexHomeConfig is the config.toml of Skalet's Codex home: its sign-in kept in a file there, in the account folder, rather than in the system's keyring, where it would be the person's own.
const CodexHomeConfig = "cli_auth_credentials_store = \"file\"\n"

func codexConfig(folder string) error {
	file := filepath.Join(folder, "config.toml")
	if text, err := os.ReadFile(file); err == nil && string(text) == CodexHomeConfig { // #nosec G304 -- in the account folder
		return nil
	}
	return files.WriteAtomic(file, []byte(CodexHomeConfig))
}
