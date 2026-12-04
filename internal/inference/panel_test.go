//go:build !first

package inference

import (
	"bytes"
	"html"
	"strings"
	"testing"
)

func TestInferencePanelChoices(t *testing.T) {
	e := Endpoint{ID: "test", Name: "Test", Key: true, Models: []Model{{ID: "qwen"}, {ID: "Claude-X"}}, Formats: Formats{AnthropicMessages: true}}
	c := runtimeChoices{Allowed: []Given{{Provider: e.ID, Model: "qwen"}}, Default: &Given{Provider: e.ID, Model: "qwen"}}
	opts := modelOptions("claude-code", []Endpoint{e}, c)
	if len(opts) != 2 || !opts[0].Selected || !opts[0].Default || opts[0].Supported || !opts[1].Supported || len(modelOptions("codex", []Endpoint{e}, c)) != 0 {
		t.Fatal(opts)
	}
	var out bytes.Buffer
	err := panel.Execute(&out, map[string]any{"runtimes": runtimeViews, "apps": []appView{{ID: "notes", Name: "<Notes>", Runtimes: map[string]runtimeChoices{"claude-code": c}}}, "endpoints": []Endpoint{e}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"&lt;Notes&gt;", "With a key", "Not supported by Anthropic", "Save", "Ollama", "Foundry Local"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal("missing", want)
		}
	}
	if !strings.Contains(html.UnescapeString(out.String()), opts[0].Value) {
		t.Fatal("selection must round-trip through the option value")
	}
}
