package tasksandbox

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Both runtimes wait for a call of Skalet's tools as long as ToolWait says, so an app's page that asks the person is
// answered, or Skalet says it wasn't, before the runtime gives up on its own.
func TestRuntimesWaitForSkaletsToolsAsLongAsToolWait(t *testing.T) {
	var settings struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(claudeSettings), &settings); err != nil {
		t.Fatal(err)
	}
	ms, err := strconv.Atoi(settings.Env["MCP_TOOL_TIMEOUT"])
	if err != nil || time.Duration(ms)*time.Millisecond != ToolWait {
		t.Fatal("Claude Code waits", settings.Env["MCP_TOOL_TIMEOUT"], "ms, not", ToolWait)
	}
	want := "tool_timeout_sec = " + strconv.Itoa(int(ToolWait/time.Second)) + " }"
	if !strings.Contains(codexConfig, want) {
		t.Fatal("Codex does not wait", ToolWait)
	}
}

// Windows' container ends a turn when the runner does.
func TestWindowsContainerEndsATurnWhenTheRunnerDoes(t *testing.T) {
	raw, err := launch{program: "/program", task: "/tasks/one", control: "/control", port: 4100}.windowsConfig()
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Process struct{ Timeout int64 } `json:"process"`
	}
	if err := json.Unmarshal(raw, &config); err != nil || config.Process.Timeout != TurnTime.Milliseconds() {
		t.Fatal("the container's limit isn't the turn's", config.Process.Timeout, err)
	}
}

// On its own sign-in, neither runtime's tools write where the runtimes keep their state in the runtime's home
// (.config/claude, .config/codex): an agent can't rewrite its sessions or what its runtime reads at the next start. On an
// endpoint's model, Skalet's sandbox holds the runtime and its tools alike, so only Claude Code's own rules keep its file
// tools out, by its home, ~.
func TestAgentsToolsLeaveTheRuntimesStateAlone(t *testing.T) {
	var settings struct {
		Permissions struct{ Deny []string } `json:"permissions"`
	}
	var own struct {
		Sandbox struct {
			Filesystem struct{ DenyWrite []string } `json:"filesystem"`
		} `json:"sandbox"`
	}
	sandbox := &own.Sandbox
	if json.Unmarshal([]byte(claudeSettings), &settings) != nil || json.Unmarshal([]byte(claudeOwn), &own) != nil {
		t.Fatal("Claude Code's settings don't read")
	}
	if !slices.Equal(sandbox.Filesystem.DenyWrite, []string{"{{.Home}}/.config"}) || !slices.Contains(settings.Permissions.Deny, "Edit(~/.config/**)") ||
		!slices.Contains(settings.Permissions.Deny, "Write(~/.config/**)") {
		t.Fatal("Claude Code's tools may write its state", settings, sandbox)
	}
	for _, folder := range []string{"codex", "claude"} {
		if !strings.Contains(codexOwn, `"{{.Home}}/.config/`+folder+`" = "deny"`) || !strings.Contains(codexReading, `"{{.Home}}/.config/`+folder+`" = "deny"`) {
			t.Fatal("Codex's tools may write", folder)
		}
	}
}
