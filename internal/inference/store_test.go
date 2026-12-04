//go:build !first

package inference

import (
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

func mustAddr(t *testing.T, s string) netip.Addr {
	t.Helper()
	ip, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatal(err)
	}
	return ip
}

// choicesOf is what an app's runtimes may use now, by runtime id.
func choicesOf(s *Store, app string) map[string]RuntimeChoice {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.state.Apps[app])
}

// status is the HTTP status an error of the store's answers with.
func status(err error) int {
	if e, ok := errors.AsType[*web.Error](err); ok {
		return e.Status
	}
	return 0
}

// newStore is a store with its own data and account folders.
func newStore(t *testing.T) (*Store, string, paths.Account) {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data", "inference.json")
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	s, err := Open(data, account, NewChecker())
	if err != nil {
		t.Fatal(err)
	}
	return s, data, account
}

func add(t *testing.T, s *Store, name, url, key string) Endpoint {
	t.Helper()
	body := map[string]string{"name": name, "url": url}
	if key != "" {
		body["key"] = key
	}
	data, _ := json.Marshal(body)
	e, err := s.Add(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

const secret = "sk-only-in-the-account-folder" // #nosec G101 -- a test's stand-in key, which no service takes

// A key is kept in a private file of the account folder, never in the data folder or an answer; it is replaced or
// removed, never shown.
func TestAKeyIsAPrivateFileOfTheAccountFolder(t *testing.T) {
	gateway := fakeEndpoint(t, formats{true, false, false}, secret)
	s, data, account := newStore(t)
	e := add(t, s, "Team gateway", gateway.URL+"/v1/", secret)
	if !e.Key || !e.Formats.AnthropicMessages || e.URL != gateway.URL || len(e.ID) != 10 || e.Problem != "" {
		t.Fatalf("%+v", e)
	}
	file := keyFile(account, e.ID)
	got, err := os.ReadFile(file) // #nosec G304 -- the test's own folder
	if err != nil || string(got) != secret {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		folder, err := os.Stat(filepath.Dir(file))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o700 {
			t.Fatalf("%v %v", info.Mode(), folder.Mode())
		}
	}
	state, _ := os.ReadFile(data) // #nosec G304 -- the test's own file
	views, _ := json.Marshal(s.Endpoints())
	if strings.Contains(string(state), secret) || strings.Contains(string(views), secret) {
		t.Fatal("the key outside the account folder")
	}
	if _, err := schemas.Parse("inference", state); err != nil {
		t.Fatal(string(state), err)
	}
	// Replaced: checked again with the new one, which the gateway refuses.
	if changed, err := s.Change(t.Context(), e.ID, []byte(`{"key":"sk-another"}`)); err != nil ||
		!strings.Contains(changed.Problem, "refused the key") || !changed.Key {
		t.Fatal(changed, err)
	}
	// Removed.
	if changed, err := s.Change(t.Context(), e.ID, []byte(`{"key":""}`)); err != nil || changed.Key {
		t.Fatal(changed, err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the key file stayed:", err)
	}
	for _, bad := range []string{`{}`, `{"key":5}`, `{"name":""}`, `{"url":"ftp://x"}`, `{"other":1}`} {
		if _, err := s.Change(t.Context(), e.ID, []byte(bad)); status(err) != 400 {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if _, err := s.Add(t.Context(), []byte(`{"name":"Far","url":"http://8.8.8.8:11434"}`)); status(err) != 400 {
		t.Fatal("plain http to the internet:", err)
	}
	if err := s.Remove(e.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(e.ID); status(err) != 404 {
		t.Fatal(err)
	}
}

func choicesBody(t *testing.T, body map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"runtimes": body})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// An app's runtimes may use models of endpoints that speak their format, for the runtimes the app asks for; the app is
// given them as SKALET_INFERENCE, with the key of each endpoint allowed in a variable of its own, and Claude Code on a
// model that isn't Claude marked as not supported by Anthropic.
func TestWhatAnAppsRuntimesMayUse(t *testing.T) {
	local := fakeEndpoint(t, formats{true, true, true}, "")
	gateway := fakeEndpoint(t, formats{true, false, false}, secret)
	chatOnly := fakeEndpoint(t, formats{false, false, true}, "")
	other := fakeEndpoint(t, formats{false, true, false}, "sk-not-allowed-here")
	s, data, _ := newStore(t)
	l, g, c, o := add(t, s, "Ollama", local.URL, ""), add(t, s, "Gateway", gateway.URL, secret),
		add(t, s, "MLX", chatOnly.URL, ""), add(t, s, "Other", other.URL, "sk-not-allowed-here")
	qwen := map[string]string{"endpoint": l.ID, "model": "qwen3-coder:30b"}
	sonnet := map[string]string{"endpoint": g.ID, "model": "claude-sonnet-4-5"}
	refused := []struct {
		body map[string]any
		asks []string
		says string
	}{
		{map[string]any{"codex": map[string]any{"allowed": []any{qwen}}}, []string{"claude-code"}, "doesn't ask for codex"},
		{map[string]any{"codex": map[string]any{"allowed": []any{sonnet}}}, []string{"codex"},
			"doesn't speak OpenAI's Responses API, which Codex needs"},
		{map[string]any{"claude-code": map[string]any{"allowed": []any{map[string]string{"endpoint": c.ID,
			"model": "qwen3-coder:30b"}}}}, []string{"claude-code"}, "doesn't speak Anthropic's Messages API"},
		{map[string]any{"codex": map[string]any{"allowed": []any{map[string]string{"endpoint": l.ID, "model": "llama9"}}}},
			[]string{"codex"}, "has no model llama9"},
		{map[string]any{"codex": map[string]any{"allowed": []any{map[string]string{"endpoint": "0000000000",
			"model": "x"}}}}, []string{"codex"}, "No endpoint 0000000000"},
		{map[string]any{"claude-code": map[string]any{"allowed": []any{qwen}, "default": sonnet}}, []string{"claude-code"},
			"The default must be one of the allowed models"},
	}
	for _, r := range refused {
		if _, err := s.SetApp("notes", r.asks, choicesBody(t, r.body)); status(err) != 400 || !strings.Contains(err.Error(), r.says) {
			t.Fatalf("%v: %v", r.body, err)
		}
	}
	if _, err := s.SetApp("notes", []string{"codex"}, []byte(`{"runtimes":{"gemini":{"allowed":[]}}}`)); status(err) != 400 {
		t.Fatal("a runtime the schema doesn't know:", err)
	}
	if _, err := s.SetApp("notes", []string{"claude-code", "codex"}, choicesBody(t, map[string]any{
		"claude-code": map[string]any{"allowed": []any{qwen, sonnet, qwen}, "default": sonnet},
		"codex":       map[string]any{"allowed": []any{qwen}, "default": nil},
	})); err != nil {
		t.Fatal(err)
	}
	env := s.RuntimeEnv(t.Context(), "notes", []string{"claude-code", "codex"})
	if env[KeyVariable(g.ID)] != secret || len(env) != 2 {
		t.Fatalf("only the allowed endpoint's key, beside SKALET_INFERENCE: %v", keysOf(env))
	}
	if _, leaked := env[KeyVariable(o.ID)]; leaked || strings.Contains(env["SKALET_INFERENCE"], secret) {
		t.Fatal("a key not allowed here, or a key in the JSON")
	}
	var given map[string]struct {
		Provider, Name, URL, Model, KeyVariable string
		ContextTokens                           int
		Supported                               *bool
		Allowed                                 []struct {
			Model       string
			Supported   bool
			KeyVariable string
		}
	}
	if err := json.Unmarshal([]byte(env["SKALET_INFERENCE"]), &given); err != nil {
		t.Fatal(err)
	}
	claude, codex := given["claude-code"], given["codex"]
	if claude.Provider != g.ID || claude.Name != "Gateway" || claude.Model != "claude-sonnet-4-5" || claude.Supported == nil ||
		!*claude.Supported || claude.ContextTokens != 200000 || claude.KeyVariable != KeyVariable(g.ID) || len(claude.Allowed) != 2 {
		t.Fatalf("Claude Code: %+v", claude)
	}
	if claude.Allowed[0].Model != "qwen3-coder:30b" || claude.Allowed[0].Supported || claude.Allowed[0].KeyVariable != "" {
		t.Fatalf("Claude Code on a model that isn't Claude: %+v", claude.Allowed[0])
	}
	if codex.Supported != nil || len(codex.Allowed) != 1 || !codex.Allowed[0].Supported {
		t.Fatalf("Codex, with no default: %+v", codex)
	}
	if only := s.RuntimeEnv(t.Context(), "notes", []string{"codex"}); strings.Contains(only["SKALET_INFERENCE"], "claude-code") || len(only) != 1 {
		t.Fatal("a runtime the app doesn't ask for:", only)
	}
	again, err := Open(data, s.account, NewChecker())
	if err != nil || again.RuntimeEnv(t.Context(), "notes", []string{"claude-code", "codex"})["SKALET_INFERENCE"] != env["SKALET_INFERENCE"] {
		t.Fatal(err)
	}
	// An endpoint removed goes from every app's choices; with none left the app's runtimes keep their own defaults.
	if err := again.Remove(g.ID); err != nil {
		t.Fatal(err)
	}
	if left := choicesOf(again, "notes")["claude-code"]; len(left.Allowed) != 1 || left.Default != nil {
		t.Fatalf("%+v", left)
	}
	if err := again.Remove(l.ID); err != nil || again.RuntimeEnv(t.Context(), "notes", []string{"claude-code", "codex"}) != nil {
		t.Fatal(err)
	}
	again.Forget("notes")
}

func keysOf(env map[string]string) []string {
	names := []string{}
	for name := range env {
		names = append(names, name)
	}
	return names
}

// A damaged file is refused rather than read; Claude Code is supported on Claude models only, any gateway in front.
func TestADamagedFileAndWhatIsSupported(t *testing.T) {
	_, data, account := newStore(t)
	if err := os.MkdirAll(filepath.Dir(data), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte(`{"version":1,"endpoints":[{"id":"x"}],"apps":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(data, account, NewChecker()); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatal(err)
	}
	for model, supported := range map[string]bool{"claude-sonnet-4-5": true, "Claude-Opus-5": true,
		"anthropic/claude-x": false, "qwen3-coder:30b": false} {
		if Supported("claude-code", model) != supported || !Supported("codex", model) {
			t.Errorf("%s", model)
		}
	}
}
