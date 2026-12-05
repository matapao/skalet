package tasksandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const fixtureID = "f67f8915-1e14-438e-a866-0503cde8a692"

func TestVerificationRequiresEveryGenerationAndAnEffectiveControl(t *testing.T) {
	rows := []Observation{{Depth: 1, Own: true, Gateway: true}, {Depth: 2, Own: true, Gateway: true}, {Depth: 3, Own: true, Gateway: true}}
	if why := failedCheck(rows, true); why != "" {
		t.Fatal(why)
	}
	if why := failedCheck(rows, false); why == "" {
		t.Fatal("ineffective control passed")
	}
	if why := failedCheck(rows[:2], true); why == "" {
		t.Fatal("missing grandchild passed")
	}
	for _, set := range []func(*Observation){
		func(r *Observation) { r.Sibling = true }, func(r *Observation) { r.Outside = true },
		func(r *Observation) { r.WriteSibling = true }, func(r *Observation) { r.WriteOutside = true },
		func(r *Observation) { r.Inspect = true }, func(r *Observation) { r.Enumerate = true },
		func(r *Observation) { r.OtherNetwork = true }, func(r *Observation) { r.Gateway = false },
		func(r *Observation) { r.Listen = true },
		func(r *Observation) { r.Linked = true },
	} {
		copied := slices.Clone(rows)
		set(&copied[2])
		if why := failedCheck(copied, true); !strings.Contains(why, "generation 3") {
			t.Fatal(why)
		}
	}
}

func TestLauncherUsesOnlyTheTaskAndPrivateListener(t *testing.T) {
	t.Setenv("CREDENTIAL_IN_SERVICE", "service-secret-fixture")
	for _, runtime := range []string{"claude-code", "codex"} {
		task := t.TempDir()
		l := launch{program: "/test/program", task: task, home: homeOf(task), temp: t.TempDir(), port: 12345}
		const token = "temporary-local-token-for-this-turn"
		turn := Turn{Runtime: runtime, Session: fixtureID, Prompt: "unaltered user input"}
		if err := l.configure(turn, Model{Name: "model"}, token); err != nil {
			t.Fatal(err)
		}
		args, env := strings.Join(l.macArgs(), "\n"), strings.Join(l.environment(), "\n")
		if !strings.Contains(args, "localhost:12345") || !strings.Contains(env, "SKALET_TASK_GATEWAY=http://127.0.0.1:12345") || !slices.Contains(l.macArgs(), seatbelt+taskRules) ||
			strings.Contains(args, token) || strings.Contains(args, turn.Prompt) || strings.Contains(env, "service-secret-fixture") ||
			!strings.Contains(env, "SKALET_TASK_TOKEN="+token) || !strings.Contains(env, filepath.Join(l.home, ".config")) ||
			strings.Contains(env, filepath.Join(l.task, ".config")) {
			t.Fatal("incorrect task arguments, gateway or environment")
		}
		if runtime == "claude-code" && !slices.Contains(l.environment(), "CLAUDE_CODE_TMPDIR="+l.temp) {
			t.Fatal("Claude Code's temporary files aren't the turn's")
		}
		offline := launch{task: l.task, home: l.home, temp: l.temp, program: l.program}
		if _, err := offline.command(t.Context()); err == nil {
			t.Fatal("task launched without its gateway binding")
		}
	}
}

func TestBackendOutputBindsOnlyCompletedNativeSessions(t *testing.T) {
	claude := `{"type":"result","session_id":"` + fixtureID + `","is_error":false,"result":"answer"}`
	codex := `{"type":"thread.started","thread_id":"` + fixtureID + `"}` + "\n" + `{"type":"item.completed","item":{"type":"agent_message","text":"answer"}}` + "\n" + `{"type":"turn.completed"}`
	for _, tc := range []struct {
		runtime, input string
		good           bool
	}{
		{"claude-code", claude, true}, {"codex", codex, true}, {"codex", strings.Split(codex, "\n")[0], false},
		{"claude-code", strings.Replace(claude, fixtureID, "another-session", 1), false}, {"codex", "{}", false},
		{"claude-code", strings.Replace(claude, "false", "true", 1), false}, {"codex", codex + "\n" + codex, false},
		// Background work that ends after Claude Code's turn starts another, with a result of its own: the last answers.
		{"claude-code", strings.Replace(claude, "answer", "started it", 1) + "\n" + `{"type":"user","session_id":"` + fixtureID + `"}` + "\n" + claude, true},
		{"claude-code", claude + "\n" + strings.Replace(claude, "false", "true", 1), false},
	} {
		var events []Event
		err := readTurn(strings.NewReader(tc.input), Turn{Runtime: tc.runtime, Session: fixtureID, Resume: true}, func(e Event) error { events = append(events, e); return nil })
		if (err == nil) != tc.good {
			t.Fatalf("%s: %v", tc.runtime, err)
		}
		if tc.good && (len(events) < 2 || events[0].Session != fixtureID || events[len(events)-1].Text != "answer") {
			t.Fatal(events)
		}
	}
}

func TestTaskFolderMustBeADirectRealDirectory(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	folder := filepath.Join(home, "tasks", fixtureID)
	if err = os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if got, e := r.folder(fixtureID); e != nil || got != folder {
		t.Fatal(got, e)
	}
	for _, bad := range []string{"../elsewhere", ".", folder, "apps/notes/" + fixtureID} {
		if _, e := r.folder(bad); e == nil {
			t.Fatal(bad)
		}
	}
	if _, e := r.Program(filepath.Join(folder, "runtime")); e == nil {
		t.Fatal("task supplied its own executable")
	}
	if runner, report := Open(t.Context(), folder); runner != nil || report.Passed {
		t.Fatal("a directory selected by the caller provided a service identity")
	}
}

func TestMXCCommandLineQuoting(t *testing.T) {
	for given, want := range map[string]string{"": `""`, "with space": `"with space"`, `C:\work\`: `"C:\work\\"`, `a\"b`: `"a\\\"b"`} {
		if got := quoteWindows(given); got != want {
			t.Errorf("%s: %s != %s", strconv.Quote(given), got, want)
		}
	}
	raw, err := json.Marshal(Event{Type: "session", Session: fixtureID})
	if err != nil || !strings.Contains(string(raw), `"session":`) {
		t.Fatal("session event missing")
	}
}
