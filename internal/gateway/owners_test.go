package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
)

func ownedStore(t *testing.T) (*Store, paths.Account, Transport) {
	t.Helper()
	account := paths.Account(t.TempDir())
	transport := func(context.Context, Request) (json.RawMessage, error) {
		return json.Marshal(Catalog{Tools: []Tool{{Name: "read", Input: json.RawMessage(`{"type":"object"}`)}, {Name: "send", Input: json.RawMessage(`{"type":"object"}`)}}, Fingerprint: strings.Repeat("a", 64)})
	}
	s, err := Open(account, transport)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, account, transport
}

func mail(id string) Definition {
	return Definition{ID: id, Kind: "http", URL: "https://mail.example/mcp"}
}

// An app's connection is its own: kept as its across a restart, listed for it alone, used by it, Skalet and nobody
// else, and its id taken from every other owner, the person's included. An app updates its own.
func TestAnAppsConnectionIsItsOwn(t *testing.T) {
	s, account, transport := ownedStore(t)
	theirs, err := s.Add(t.Context(), "notes", mail("work-mail"), "")
	if err != nil || theirs.App != "notes" {
		t.Fatal("an app's connection", theirs.App, err)
	}
	if _, err := s.Add(t.Context(), "", mail("shared"), ""); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"", "ledger"} {
		if _, err := s.Add(t.Context(), other, mail("work-mail"), ""); !errors.Is(err, ErrTaken) {
			t.Fatal("another took an app's connection's id:", other, err)
		}
	}
	if _, err := s.Add(t.Context(), "notes", mail("shared"), ""); !errors.Is(err, ErrTaken) {
		t.Fatal("an app took the owner's connection's id", err)
	}
	if _, err := s.Add(t.Context(), "notes", mail("work-mail"), ""); err != nil {
		t.Fatal("an app couldn't update its own", err)
	}
	s.Close()
	again, err := Open(account, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	owned := again.Owned("notes")
	if len(owned) != 1 || owned[0].ID != "work-mail" || len(again.Owned("ledger")) != 0 || !again.OwnedBy("notes", "work-mail") ||
		again.OwnedBy("ledger", "work-mail") || again.OwnedBy("notes", "shared") {
		t.Fatal("an app's own connections", owned)
	}
	if e := owned[0]; !e.UsableBy("notes") || !e.UsableBy("") || e.UsableBy("ledger") {
		t.Fatal("an app's connection is used by others")
	}
	if shared := again.Owned("")[0]; !shared.UsableBy("notes") || !shared.UsableBy("ledger") {
		t.Fatal("the owner's connection isn't every app's")
	}
}

// The owner's word is a floor: an app's rule only tightens the owner's, an app's connection the owner turned off stays
// off until they turn it on, re-adding it included, and an app turns on and off its own alone.
func TestTheOwnersWordIsAnAppsFloor(t *testing.T) {
	s, _, _ := ownedStore(t)
	e, err := s.Add(t.Context(), "notes", mail("work-mail"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAppRules("notes", "work-mail", e.Revision, map[string]string{"send": RuleAsk}, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRule("work-mail", e.Revision, "read", RuleOff); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAppRules("notes", "work-mail", e.Revision, map[string]string{"read": RuleOn}, ""); err != nil {
		t.Fatal(err)
	}
	got := s.Owned("notes")[0]
	if got.Rule("send") != RuleAsk || got.Rule("read") != RuleOff || got.OwnerRule("send") != RuleOn || got.AppRule("send") != RuleAsk {
		t.Fatal("an app's rule loosened the owner's, or didn't tighten it", got.Rules, got.AppRules)
	}
	for _, refused := range []struct{ app, id, tool string }{{"ledger", "work-mail", "send"}, {"", "work-mail", "send"}, {"notes", "work-mail", "delete"}} {
		if err := s.SetAppRules(refused.app, refused.id, got.Revision, map[string]string{refused.tool: RuleOff}, ""); !errors.Is(err, ErrUnavailable) {
			t.Fatal("an app's rule set by", refused, err)
		}
	}
	if err := s.SwitchFor("notes", "work-mail", got.Revision, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SwitchFor("ledger", "work-mail", s.Owned("notes")[0].Revision, false); !errors.Is(err, ErrUnavailable) {
		t.Fatal("another app switched an app's connection", err)
	}
	if err := s.Change("work-mail", s.Owned("notes")[0].Revision, false, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SwitchFor("notes", "work-mail", s.Owned("notes")[0].Revision, true); !errors.Is(err, ErrOwnerOff) {
		t.Fatal("an app turned on what the owner turned off", err)
	}
	if again, err := s.Add(t.Context(), "notes", mail("work-mail"), ""); err != nil || !again.OwnerOff || again.Rule("read") != RuleOff {
		t.Fatal("an app's update undid the owner's word", again, err)
	}
	if err := s.Change("work-mail", s.Owned("notes")[0].Revision, true, false); err != nil {
		t.Fatal(err)
	}
	if got := s.Owned("notes")[0]; !got.Enabled || got.OwnerOff {
		t.Fatal("the owner's on didn't hold", got)
	}
}

// An app has as many connections as an app may, and a removed app's go with it.
func TestAnAppsConnectionsAreBoundedAndGoWithIt(t *testing.T) {
	s, _, _ := ownedStore(t)
	for i := range appConnections {
		if _, err := s.Add(t.Context(), "notes", mail("mail-"+strconv.Itoa(i)), ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Add(t.Context(), "notes", mail("one-more"), ""); err == nil {
		t.Fatal("an app had more connections than an app may")
	}
	if _, err := s.Add(t.Context(), "ledger", mail("theirs"), ""); err != nil {
		t.Fatal("one app's connections held up another's", err)
	}
	if err := s.Forget(t.Context(), "notes"); err != nil {
		t.Fatal(err)
	}
	if len(s.Owned("notes")) != 0 || len(s.Owned("ledger")) != 1 {
		t.Fatal("a removed app's connections stayed, or another's went")
	}
}
