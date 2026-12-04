package runtimes

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "my-claude", "claude":
		os.Exit(claudeFixture(os.Args[1:]))
	case "codex":
		os.Exit(codexFixture(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func claudeFixture(args []string) int {
	if os.Getenv("ANTHROPIC_API_KEY")+os.Getenv("CODEX_HOME")+os.Getenv("SKALET_DATA") != "" {
		return 9
	}
	state := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "signed-in")
	switch strings.Join(args, " ") {
	case "--version":
		fmt.Println("2.1.0 (Claude Code)")
	case "auth status --json":
		_, err := os.Stat(state) // #nosec G703 -- fixture path supplied by the test in its temporary directory.
		fmt.Printf("{\"loggedIn\":%t}\n", err == nil)
		if err != nil {
			return 1
		}
	case "auth login --claudeai":
		fmt.Println("Opening https://user:secret@evil.example/steal")
		fmt.Println("Or open \x1b]8;;https://claude.ai/oauth/authorize?code=true&state=abc\x07this page\x1b]8;;\x07")
		fmt.Print("Paste code here if prompted > ")
		code, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if strings.TrimSpace(code) != "the-code#state" || os.WriteFile(state, nil, 0600) != nil { // #nosec G703 -- fixture path supplied by the test in its temporary directory.
			return 1
		}
		fmt.Println("Login successful.")
	default:
		return 2
	}
	return 0
}

func codexFixture(args []string) int {
	if os.Getenv("OPENAI_API_KEY")+os.Getenv("CLAUDE_CONFIG_DIR") != "" {
		return 9
	}
	home := os.Getenv("CODEX_HOME")
	switch strings.Join(args, " ") {
	case "--version":
		fmt.Println("codex-cli 0.200.0")
	case "login status":
		if _, err := os.Stat(filepath.Join(home, "auth.json")); err != nil { // #nosec G703 -- fixture path supplied by the test in its temporary directory.
			fmt.Println("Not logged in")
			return 1
		}
		fmt.Println("Logged in using ChatGPT")
	case "login --device-auth":
		fmt.Println("1. Open this link in your browser and sign in to your account\n   \x1b[94mhttps://auth.openai.com/codex/device\x1b[0m\n\n2. Enter this one-time code\n   ABCD-12345")
		for {
			if _, err := os.Stat(filepath.Join(home, "approved")); err == nil { // #nosec G703 -- fixture path supplied by the test in its temporary directory.
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := os.WriteFile(filepath.Join(home, "auth.json"), []byte("{}"), 0600); err != nil { // #nosec G703 -- fixture path supplied by the test in its temporary directory.
			return 1
		}
	case "login":
		fmt.Println("Starting local login server on http://localhost:1455.\nIf your browser did not open, navigate to this URL to authenticate:\n\nhttps://auth.openai.com/oauth/authorize?response_type=code&client_id=app_x&state=y")
		cmd := exec.CommandContext(context.Background(), os.Args[0], "--wait") // #nosec G204 G702 -- runs the Go toolchain or test executable with fixture arguments.
		if cmd.Start() != nil {
			return 1
		}
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		if os.WriteFile(filepath.Join(home, "child.pid"), []byte(strconv.Itoa(cmd.Process.Pid)), 0600) != nil { // #nosec G703 -- fixture path supplied by the test in its temporary directory.
			return 1
		}
		time.Sleep(5 * time.Minute)
	case "--wait":
		time.Sleep(5 * time.Minute)
	default:
		return 2
	}
	return 0
}

func vendorFixture(t *testing.T, name string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe) // #nosec G304 -- reads the test executable or its temporary fixture.
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, b, 0700); err != nil { // #nosec G306 G703 -- the test fixture requires owner execute permission.
		t.Fatal(err)
	}
}
