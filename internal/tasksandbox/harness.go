package tasksandbox

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A runtime's settings for a session: those every session has, and those of its kind. On an endpoint's model, Skalet's
// sandbox holds the runtime and all it does, with the runtime's own sandbox off (claude-settings.json,
// codex-endpoint.toml); on its own sign-in, the runtime's own sandbox holds its shell, set to the task folder, the
// runtime's home and the turn's temporary folder, and its own rules its file tools (claude-own.json, codex-own.toml), and
// Skalet's sandbox doesn't hold it (policy.go). A profile names a turn's own places by {{.Task}}, {{.Home}} and
// {{.Temp}}, and its gateway's port by {{.Port}}, which the launch binds (bind).
//
//go:embed profiles/claude-settings.json
var claudeSettings string

//go:embed profiles/claude-own.json
var claudeOwn string

//go:embed profiles/claude-mcp.json
var claudeMCP string

//go:embed profiles/claude-arguments.json
var claudeArguments string

//go:embed profiles/codex.toml
var codexConfig string

//go:embed profiles/codex-endpoint.toml
var codexEndpoint string

//go:embed profiles/codex-own.toml
var codexOwn string

//go:embed profiles/codex-reading.toml
var codexReading string

//go:embed profiles/codex-arguments.json
var codexArguments string

// claudeInstructions is the file that holds an app's instructions for Claude Code's turn (launch.instructions).
const claudeInstructions = "app-instructions.md"

// instructions is where Claude Code reads an app's instructions for the turn. On an endpoint's model it runs in
// Skalet's sandbox, which follows no link out of the task and the home, and reads them from its own folder in the home.
// On its own sign-in it runs outside, and reads them from the turn's control folder, which no agent reaches: a process
// an earlier turn left in the home could swap a file there for a link to anything the service may read.
func (l launch) instructions() string {
	if l.own != "" {
		return filepath.Join(l.control, claudeInstructions)
	}
	return filepath.Join(l.home, ".config", "claude", claudeInstructions)
}

// writeInstructions writes an app's instructions where Claude Code reads them: its documented flag for a file keeps
// them off the command line, which every local account can read. In the home, the file is written through the home's
// handle, as a previous turn can make links there, and a turn without instructions takes the last turn's away.
func (l launch) writeInstructions(home *os.Root, instructions []string) error {
	data := []byte(strings.Join(instructions, "\n\n"))
	if l.own != "" {
		if len(instructions) == 0 {
			return nil
		}
		return os.WriteFile(l.instructions(), data, 0600) // #nosec G703 -- the turn's own new, private control folder
	}
	name := filepath.Join(".config", "claude", claudeInstructions)
	if len(instructions) == 0 {
		if err := home.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return home.WriteFile(name, data, 0600)
}

// input is what a turn gives its runtime on standard input, never its command line, where every process of the same
// user could read it: the prompt, with the links to its files on a session's first turn (told), and for Codex an
// app's instructions ahead of it, as it has no file form for them (model_instructions_file would replace its own).
// Claude Code reads its instructions from a file (instructions).
func input(t Turn, task string) string {
	if t.Runtime == "codex" && len(t.Instructions) > 0 {
		return strings.Join(t.Instructions, "\n\n") + "\n\n" + told(t, task)
	}
	return told(t, task)
}

// Model is what a turn's runtime runs on: a model of an endpoint the owner added, through the turn's gateway, or the
// runtime's own sign-in, kept in its own folder (Own), on a model it names or on its own default.
type Model struct {
	Name string
	Own  string
}

func (l *launch) configure(t Turn, m Model, token string) error {
	port := strconv.Itoa(l.port)
	base := "http://127.0.0.1:" + port
	l.env = []string{"SKALET_TASK_TOKEN=" + token, "SKALET_TASK_GATEWAY=" + base}
	l.own = m.Own
	state := filepath.Join(l.home, ".config")
	if t.Effort != "" && !slices.Contains([]string{"low", "medium", "high", "xhigh", "max", "minimal"}, t.Effort) {
		return errors.New("invalid runtime effort")
	}
	if t.Runtime == "claude-code" {
		// Its own temporary files, and its commands', go in the turn's, rather than in a folder under /tmp that every
		// turn would share (tempPathMax).
		l.env = append(l.env, "CLAUDE_CODE_TMPDIR="+l.temp, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1")
		if m.Own != "" {
			l.env = append(l.env, "CLAUDE_CONFIG_DIR="+m.Own)
		} else {
			l.env = append(l.env, "CLAUDE_CONFIG_DIR="+filepath.Join(state, "claude"), "ANTHROPIC_BASE_URL="+base, "ANTHROPIC_API_KEY="+token)
		}
		if err := json.Unmarshal([]byte(claudeArguments), &l.args); err != nil {
			return err
		}
		settings, err := l.claudeConfig()
		if err != nil {
			return err
		}
		l.args = append(l.args, "--settings", settings, "--mcp-config", claudeMCP)
		if m.Name != "" {
			l.args = append(l.args, "--model", m.Name)
		}
		if len(t.Instructions) > 0 {
			// Appended to Claude Code's own system prompt; Run wrote the file. A resumed conversation keeps the prompt
			// it recorded first until it is compacted, as Claude Code documents.
			l.args = append(l.args, "--append-system-prompt-file", l.instructions())
		}
		if t.Effort != "" {
			l.args = append(l.args, "--effort", t.Effort)
		}
		if t.Resume {
			l.args = append(l.args, "--resume", t.Session)
		} else {
			l.args = append(l.args, "--session-id", t.Session)
		}
		return nil
	}
	config := codexConfig + codexEndpoint
	if m.Own != "" {
		l.env = append(l.env, "CODEX_HOME="+m.Own)
		config = codexConfig + codexOwn
		if l.reads != "" {
			config += codexReading
		}
	} else {
		l.env = append(l.env, "CODEX_HOME="+filepath.Join(state, "codex"))
	}
	// Each checked-in line is one complete native TOML assignment, with the launch's values bound in its strings.
	for line := range strings.SplitSeq(l.bind(config), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			l.args = append(l.args, "--config", line)
		}
	}
	if t.Effort != "" {
		l.args = append(l.args, "--config", "model_reasoning_effort="+strconv.Quote(t.Effort))
	}
	if dir := developerDir(); dir != "" {
		// Codex's commands get the core of its environment alone (codex.toml): the developer tools they use, set.
		l.args = append(l.args, "--config", "shell_environment_policy.set.DEVELOPER_DIR="+strconv.Quote(dir))
	}
	var args []string
	if err := json.Unmarshal([]byte(codexArguments), &args); err != nil {
		return err
	}
	l.args = append(l.args, args...)
	if m.Name != "" {
		l.args = append(l.args, "--model", m.Name)
	}
	if t.Resume {
		l.args = append(l.args, "resume", t.Session)
	}
	for _, picture := range pictures(t, l.task) {
		// Its value attached: one apart would take the "-" after it as another picture, not the prompt on stdin.
		l.args = append(l.args, "--image="+picture)
	}
	l.args = append(l.args, "-")
	return nil
}

// bind puts the launch's own values in a profile: its gateway's port, and its task folder, home and temporary folder,
// each as a JSON string's content, which is a TOML string's too.
func (l launch) bind(profile string) string {
	quoted := func(s string) string {
		data, _ := json.Marshal(s)
		return string(data[1 : len(data)-1])
	}
	return strings.NewReplacer("{{.Port}}", strconv.Itoa(l.port), "{{.Task}}", quoted(l.task), "{{.Home}}", quoted(l.home),
		"{{.Temp}}", quoted(l.temp)).Replace(profile)
}

// claudeConfig is Claude Code's settings for the session: claude-settings.json, with claude-own.json's over them on its
// own sign-in, each section setting by setting, and set to read for a reading session (readingClaude).
func (l *launch) claudeConfig() (string, error) {
	if l.own == "" && l.reads == "" {
		return claudeSettings, nil
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(claudeSettings), &settings); err != nil {
		return "", err
	}
	if l.own != "" {
		var own map[string]any
		if err := json.Unmarshal([]byte(l.bind(claudeOwn)), &own); err != nil {
			return "", err
		}
		for name, value := range own {
			section, _ := settings[name].(map[string]any)
			if over, ok := value.(map[string]any); ok && section != nil {
				maps.Copy(section, over)
			} else {
				settings[name] = value
			}
		}
	}
	if l.reads != "" {
		var err error
		if l.args, err = readingClaude(settings, l.reads, l.args); err != nil {
			return "", err
		}
	}
	data, err := json.Marshal(settings)
	return string(data), err
}

// Decode only the protocol fields Skalet shows. Never forward logs, account data or
// a child-selected path to the service. The native session id is bound by the engine.
func readTurn(r io.Reader, t Turn, emit func(Event) error) error {
	// maxOutput bounds what a runtime may print in one turn, and maxLine one line of it, a JSON event: far past a
	// turn's answer and its tools' results, which Skalet bounds before they reach the runtime.
	const maxOutput, maxLine = 16 << 20, 2 << 20
	limited := &io.LimitedReader{R: r, N: maxOutput + 1}
	scan := bufio.NewScanner(limited)
	scan.Buffer(make([]byte, 32768), maxLine)
	session, completed := "", false
	for scan.Scan() {
		var msg struct {
			Type    string                      `json:"type"`
			Session string                      `json:"session_id"`
			Thread  string                      `json:"thread_id"`
			Result  string                      `json:"result"`
			Failed  bool                        `json:"is_error"`
			Item    struct{ Type, Text string } `json:"item"`
		}
		if len(scan.Bytes()) == 0 {
			continue
		}
		// Codex ends its turn with turn.completed. Claude Code prints a result for each turn it takes: where background
		// work it started ends after its turn, it takes one more turn with the outcome, and the last result is the answer.
		if json.Unmarshal(scan.Bytes(), &msg) != nil || msg.Type == "" || limited.N == 0 || (completed && t.Runtime == "codex") {
			return errors.New("invalid response from the isolated runtime")
		}
		id := msg.Session
		if t.Runtime == "codex" {
			id = msg.Thread
		}
		if id != "" {
			if !sessionID.MatchString(id) || ((t.Resume || t.Runtime == "claude-code") && id != t.Session) || (session != "" && session != id) {
				return errors.New("isolated runtime changed its session identifier")
			}
			if session == "" {
				session = id
				if err := emit(Event{Type: "session", Session: id}); err != nil {
					return err
				}
			}
		}
		switch msg.Type {
		case "result":
			if t.Runtime != "claude-code" || msg.Failed {
				return errors.New("the isolated runtime reported an unsuccessful turn")
			}
			completed = true
			if err := emit(Event{Type: "text", Text: msg.Result}); err != nil {
				return err
			}
		case "item.completed":
			if t.Runtime == "codex" && msg.Item.Type == "agent_message" {
				if err := emit(Event{Type: "text", Text: msg.Item.Text}); err != nil {
					return err
				}
			}
		case "turn.completed":
			completed = t.Runtime == "codex"
		case "turn.failed", "error":
			return errors.New("the isolated runtime reported an unsuccessful turn")
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if limited.N == 0 || !completed || session == "" {
		return errors.New("the isolated runtime ended without confirming the turn")
	}
	return nil
}
