//go:build !first

package server

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/inference"
)

// endpointKey is the fake endpoint's key: it must reach only the account folder and the app allowed it.
const endpointKey = "sk-endpoint-key-for-the-test"

// fakeEndpoint answers as an OpenAI- and Anthropic-format server does with a key (Ollama's compatibility, a gateway's):
// its models, and a request no model can run refused as invalid. It runs no model.
func fakeEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-oss:20b","max_model_len":131072},{"id":"qwen3-coder:30b"}]}`))
	})
	for _, path := range []string{"/v1/messages", "/v1/responses"} {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"model is required"}}`))
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer "+endpointKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

// The owner adds an endpoint with its key and lets an app's runtimes use its models; the app's turns are given them
// privately, as SKALET_INFERENCE and the key in a variable of its own, and its page never; the key is in the account
// folder alone, never in the data folder, an answer or Skalet's output.
func TestInferenceThroughTheLauncher(t *testing.T) {
	r := start(t)
	endpoint := fakeEndpoint(t)
	body, _ := json.Marshal(map[string]string{"name": "Ollama on this computer", "url": endpoint.URL, "key": endpointKey})
	status, text := send(t, "POST", r.url("/api/inference/endpoints"), string(body), nil)
	var added inference.Endpoint
	if status.StatusCode != 201 || json.Unmarshal([]byte(text), &added) != nil || !added.Key ||
		!added.Formats.AnthropicMessages || !added.Formats.OpenAIResponses || strings.Contains(text, endpointKey) {
		t.Fatal(status.StatusCode, text)
	}
	if status, _ := send(t, "POST", r.url("/api/inference/endpoints"), `{"name":"x","url":"http://8.8.8.8:1"}`, nil); status.StatusCode != 400 {
		t.Fatal("plain http to the internet:", status.StatusCode)
	}
	if status, _ := send(t, "POST", r.url("/api/inference/endpoints"), `{"name":"x"}`, nil); status.StatusCode != 400 {
		t.Fatal("a body its schema refuses:", status.StatusCode)
	}
	response, view := installApp(t, r, askingFor(t, "asks-for-both", "claude-code", "codex"))
	if response.StatusCode != 201 || view.Open == nil {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	choice := map[string]string{"endpoint": added.ID, "model": "gpt-oss:20b"}
	choices, _ := json.Marshal(map[string]any{"runtimes": map[string]any{
		"codex":       map[string]any{"allowed": []any{choice}, "default": choice},
		"claude-code": map[string]any{"allowed": []any{choice}, "default": nil},
	}})
	if status, text := send(t, "PUT", r.url("/api/inference/apps/asks-for-both"), string(choices), nil); status.StatusCode != 200 ||
		!strings.Contains(text, `"id":"asks-for-both"`) {
		t.Fatal(status.StatusCode, text)
	}
	if status, _ := send(t, "PUT", r.url("/api/inference/apps/no-such-app"), string(choices), nil); status.StatusCode != 404 {
		t.Fatal("an app not installed:", status.StatusCode)
	}
	status, text = send(t, "GET", *view.Open+"/.skalet/host/session", "", nil)
	if status.StatusCode != 200 {
		t.Fatal(status.StatusCode, text)
	}
	var given map[string]struct {
		URL, Model, KeyVariable string
		ContextTokens           int
		Supported               *bool
		Allowed                 []struct{ Supported bool }
	}
	if strings.Contains(text, "SKALET_INFERENCE") || strings.Contains(text, endpoint.URL) || strings.Contains(text, endpointKey) {
		t.Fatal("provider settings reached an app's page")
	}
	h, err := r.server.turnHeaders(t.Context(), "asks-for-both", "codex", "test-capability")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawStdEncoding.DecodeString(h.Get("X-Skalet-Session-Settings"))
	var settings map[string]string
	if err != nil || json.Unmarshal(raw, &settings) != nil {
		t.Fatal("missing private session settings")
	}
	if err := json.Unmarshal([]byte(settings["SKALET_INFERENCE"]), &given); err != nil {
		t.Fatal(settings, err)
	}
	codex, claude := given["codex"], given["claude-code"]
	if codex.URL != endpoint.URL || codex.Model != "gpt-oss:20b" || codex.ContextTokens != 131072 || codex.Supported == nil ||
		!*codex.Supported || codex.KeyVariable != inference.KeyVariable(added.ID) {
		t.Fatalf("codex: %+v", codex)
	}
	if claude.Supported != nil || len(claude.Allowed) != 1 || claude.Allowed[0].Supported {
		t.Fatalf("Claude Code, on a model that isn't Claude: %+v", claude)
	}
	if settings[inference.KeyVariable(added.ID)] != endpointKey {
		t.Fatal("the approved key was missing from the session worker request")
	}
	status, text = send(t, "GET", r.url("/api/inference"), "", nil)
	if status.StatusCode != 200 || !strings.Contains(text, `"asks-for-both"`) || strings.Contains(text, endpointKey) {
		t.Fatal(status.StatusCode, text)
	}
	if strings.Contains(r.out.String(), endpointKey) {
		t.Fatal("the key in Skalet's output")
	}
	_ = filepath.WalkDir(r.data, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			// #nosec G304 G122 -- the test's own data folder, which nothing else writes while it reads
			if data, _ := os.ReadFile(path); strings.Contains(string(data), endpointKey) {
				t.Errorf("the key in the data folder: %s", path)
			}
		}
		return nil
	})
	if status, _ := send(t, "POST", r.url("/api/inference/endpoints/"+added.ID+"/check"), "", nil); status.StatusCode != 200 {
		t.Fatal("checked again:", status.StatusCode)
	}
	if status, _ := send(t, "DELETE", r.url("/api/inference/endpoints/"+added.ID), "", nil); status.StatusCode != 204 {
		t.Fatal("removed:", status.StatusCode)
	}
}
