package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
)

// The owner's rule for a tool is kept across a restart, is on until they say otherwise, and changes no revision; a
// rule for a tool the connector hasn't, or set from a stale view of it, is refused.
func TestTheOwnersRuleForEachTool(t *testing.T) {
	account := paths.Account(t.TempDir())
	transport := func(context.Context, Request) (json.RawMessage, error) {
		return json.Marshal(Catalog{Tools: []Tool{{Name: "read", Input: json.RawMessage(`{"type":"object"}`)}, {Name: "send", Input: json.RawMessage(`{"type":"object"}`)}}, Fingerprint: strings.Repeat("a", 64)})
	}
	s, err := Open(account, transport)
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.Add(t.Context(), "", Definition{ID: "mail", Kind: "http", URL: "https://mail.example/mcp"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if e.Rule("send") != RuleOn {
		t.Fatal("a new tool isn't on")
	}
	for _, refused := range []struct{ revision, tool, rule string }{{e.Revision, "send", "maybe"}, {e.Revision, "delete", RuleAsk}, {"stale", "send", RuleAsk}} {
		if err := s.SetRule("mail", refused.revision, refused.tool, refused.rule); err == nil {
			t.Fatal("took", refused)
		}
	}
	if err := s.SetRule("mail", e.Revision, "send", RuleAsk); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRule("mail", e.Revision, "read", RuleOff); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRule("nope", e.Revision, "read", RuleOff); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	s.Close()
	again, err := Open(account, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	got := again.List(false)[0]
	if got.Rule("send") != RuleAsk || got.Rule("read") != RuleOff || got.Revision != e.Revision {
		t.Fatal("the rules weren't kept, or changed the revision", got.Rules, got.Revision)
	}
	if err := again.SetRule("mail", e.Revision, "read", RuleOn); err != nil || again.List(false)[0].Rule("read") != RuleOn || len(again.List(false)[0].Rules) != 1 {
		t.Fatal("turning a tool back on kept its rule", err)
	}
}
