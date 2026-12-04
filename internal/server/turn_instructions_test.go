package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"skalet.app/skalet/internal/tasksandbox"
)

// Skalet's own turns, the sidebar's, take no instructions: what the person asks reaches the runtime as it is.
func TestSkaletsOwnTurnsRefuseInstructions(t *testing.T) {
	s := &Server{}
	for _, body := range []string{
		`{"runtime":"codex","prompt":"hi","instructions":["Be brief."]}`,
		`{"runtime":"codex","prompt":"hi","instructions":[]}`,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/assistant/turns", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.assistantTurn(w, req)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "take no instructions") {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
}

// An app's turn brings the app's own instructions and a long prompt to the engine, within their limits.
func TestAnAppsTurnCarriesItsInstructions(t *testing.T) {
	r := start(t)
	m := r.server.Apps
	if _, err := m.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	s := &Server{Apps: m, o: Options{TaskHome: t.TempDir()}}
	s.owner = &ownerTools{s: s}
	var sent []engineTurn
	s.o.executeTask = func(_ *Server, _ context.Context, _, _ string, body []byte, _ http.Header) (*http.Response, error) {
		var input engineTurn
		if err := json.Unmarshal(body, &input); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, input)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("event: done\ndata: {\"ok\":true,\"text\":\"done\"}\n\n"))}, nil
	}
	post := func(v any) *httptest.ResponseRecorder {
		data, _ := json.Marshal(v)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/.skalet/host/session", strings.NewReader(string(data)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.appSessionFor(w, req, "reports")
		return w
	}
	type turn struct {
		Runtime      string   `json:"runtime"`
		Prompt       string   `json:"prompt"`
		Instructions []string `json:"instructions,omitempty"`
	}
	prompt := strings.Repeat("a long request ", 40<<10/15) // 40 KiB: refused at 8,000 characters before
	instructions := []string{"The company writes in Norwegian.", "The unit signs off as \"Support\"."}
	if w := post(turn{"codex", prompt, instructions}); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(sent) != 1 || !slices.Equal(sent[0].Instructions, instructions) || sent[0].Prompt != strings.TrimSpace(prompt) {
		t.Fatalf("the engine got %+v", sent)
	}
	long := strings.Repeat("i", tasksandbox.MaxInstructionBytes)
	for name, body := range map[string]turn{
		"a prompt over its limit":     {"codex", strings.Repeat("p", tasksandbox.MaxPromptBytes+1), nil},
		"too many instructions":       {"codex", "p", slices.Repeat([]string{"i"}, tasksandbox.MaxInstructions+1)},
		"an instruction over limit":   {"codex", "p", []string{long + "i"}},
		"instructions over all limit": {"codex", "p", []string{long, long, "i"}},
		"an empty instruction":        {"codex", "p", []string{" "}},
	} {
		if w := post(body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if len(sent) != 1 {
		t.Fatalf("a refused turn reached the engine: %d", len(sent))
	}
}

// A turn's end names what an app can act on: a session without its workspace, a workspace another turn holds.
func TestATurnsEndSaysWhyItEnded(t *testing.T) {
	for _, c := range []struct {
		err   error
		ended string
	}{
		{tasksandbox.ErrUnknownSession, "session-not-found"},
		{tasksandbox.ErrWorkspaceBusy, "workspace-busy"},
		{errors.New("other"), ""},
	} {
		done := turnEnd("", c.err, false)
		if done["ok"] != false || done["error"] == nil || (c.ended != "" && done["ended"] != c.ended) ||
			(c.ended == "" && done["ended"] != nil) {
			t.Errorf("%v: %v", c.err, done)
		}
	}
	if done := turnEnd("reply", nil, true); done["ok"] != true || done["text"] != "reply" || done["cancelled"] != true || done["error"] != nil {
		t.Errorf("%v", done)
	}
}
