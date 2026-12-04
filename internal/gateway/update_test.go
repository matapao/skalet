package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
)

func ledgerAPI(description string) Definition {
	return Definition{ID: "ledger", Kind: "api", API: json.RawMessage(description)}
}

// An update gives an api connection a new description where it is, keeping what still fits it: the inputs it still
// takes, whether it is on, and the rules of the tools it still has. Only its owner updates it, at the same address.
func TestAnUpdateKeepsWhatStillFits(t *testing.T) {
	const base = "https://ledger.example"
	s, e := added(t, paths.Account(t.TempDir()), described(base), map[string]string{"company": "acme", "api_key": "k-1"})
	for tool, rule := range map[string]string{"export": RuleOff, "remove_contact": RuleAsk} {
		if err := s.SetRule("ledger", e.Revision, tool, rule); err != nil {
			t.Fatal(err)
		}
	}
	next := strings.Replace(described(base), `{"name":"remove_contact","method":"DELETE","path":"/contacts/{id}","params":[{"name":"id","in":"path","type":"integer","required":true}]},`, "", 1)
	next = strings.Replace(next, `"pattern":"[a-z0-9-]+"`, `"pattern":"[0-9]+"`, 1)
	got, err := s.Update(t.Context(), "", "ledger", e.Revision, ledgerAPI(next))
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision == e.Revision || !got.Enabled || !got.HasSignIn || !slices.Equal(got.Filled, []string{"api_key"}) || got.Values["company"] != "" ||
		got.Rule("export") != RuleOff || len(got.Rules) != 1 || slices.ContainsFunc(got.Tools, func(t Tool) bool { return t.Name == "remove_contact" }) {
		t.Fatal("an update didn't keep what still fits", got)
	}
	if listed := s.List(true)[0]; listed.Revision != got.Revision || string(listed.API) != next {
		t.Fatal("an update wasn't kept")
	}
	if _, err := s.Update(t.Context(), "", "ledger", e.Revision, ledgerAPI(next)); !errors.Is(err, ErrChanged) {
		t.Fatal("an update of a revision seen before", err)
	}
	if _, err := s.Update(t.Context(), "notes", "ledger", got.Revision, ledgerAPI(next)); !errors.Is(err, ErrUnavailable) {
		t.Fatal("an app updated the owner's connection", err)
	}
	for why, d := range map[string]Definition{
		"another address": ledgerAPI(described("https://books.example")),
		"another id":      {ID: "books", Kind: "api", API: json.RawMessage(next)},
		"another kind":    {ID: "ledger", Kind: "http", URL: base + "/mcp"},
	} {
		if _, err := s.Update(t.Context(), "", "ledger", got.Revision, d); err == nil || errors.Is(err, ErrChanged) {
			t.Fatal("an update to", why, err)
		}
	}
}

// A sign-in's token stays through an update that describes the sign-in as before and keeps the inputs it reads; any
// other update ends it, revoked.
func TestAnUpdateKeepsASignInDescribedAlike(t *testing.T) {
	p, description, authorized := browserSignIn(t, 0)
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"client_id": "cid"})
	signIn := func(revision string) Entry {
		t.Helper()
		q := begin(t, s, revision, authorized)
		if w := back(t, s, "state="+q.Get("state")+"&code=code-1"); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		return s.List(false)[0]
	}
	signed := signIn(e.Revision)
	more := strings.Replace(description, `"operations":[`, `"operations":[{"name":"whoareyou","method":"GET","path":"/you"},`, 1)
	kept, err := s.Update(t.Context(), "", "ledger", signed.Revision, ledgerAPI(more))
	if err != nil || !kept.HasSignIn || len(kept.Tools) != 2 || len(p.revocations()) != 0 {
		t.Fatal("an update with the same sign-in ended it", err)
	}
	if got, err := credentialOf(t, s, kept); err != nil || got != "Bearer access-one" {
		t.Fatal(got, err)
	}
	scoped, err := s.Update(t.Context(), "", "ledger", kept.Revision, ledgerAPI(strings.Replace(more, `"scopes":["contacts","offline"]`, `"scopes":["contacts"]`, 1)))
	if err != nil || scoped.HasSignIn || len(p.revocations()) != 1 {
		t.Fatal("an update with another sign-in kept the token", err, p.revocations())
	}
	again, err := s.Update(t.Context(), "", "ledger", scoped.Revision, ledgerAPI(more))
	if err != nil {
		t.Fatal(err)
	}
	signed = signIn(again.Revision)
	narrower := strings.Replace(more, `{"name":"client_id","label":"Client ID"}`, `{"name":"client_id","label":"Client ID","pattern":"[0-9]+"}`, 1)
	if dropped, err := s.Update(t.Context(), "", "ledger", signed.Revision, ledgerAPI(narrower)); err != nil || dropped.HasSignIn || dropped.Filled != nil || len(p.revocations()) != 2 {
		t.Fatal("an update that dropped the sign-in's client kept its token", err)
	}
}

// A connection that calls with a bearer token takes a new one in place, if its server does: whether it is on and its
// rules stay. Neither a connection that signs in nor an api connection takes one.
func TestABearerTokenIsReplacedInPlace(t *testing.T) {
	var sent []string
	s, err := Open(paths.Account(t.TempDir()), func(_ context.Context, r Request) (json.RawMessage, error) {
		sent = append(sent, r.Bearer)
		if r.Bearer == "refused" {
			return nil, &challenged{header: `Bearer resource_metadata="https://mail.example/.well-known/oauth-protected-resource"`}
		}
		return json.Marshal(Catalog{Tools: []Tool{{Name: "send", Input: json.RawMessage(`{"type":"object"}`)}}, Fingerprint: strings.Repeat("a", 64)})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	e, err := s.Add(t.Context(), "notes", mail("work-mail"), "token-1")
	if err != nil || !e.HasBearer || !e.HasSignIn {
		t.Fatal("a bearer token isn't said to be held", e, err)
	}
	if err := s.Change("work-mail", e.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	e = s.List(true)[0]
	if err := s.SetAppRules("notes", "work-mail", e.Revision, map[string]string{"send": RuleAsk}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBearer(t.Context(), "work-mail", e.Revision, "refused"); err == nil || !strings.Contains(err.Error(), "refused the bearer token") {
		t.Fatal("a token the server refused was taken", err)
	}
	for _, bad := range []string{"", "two words"} {
		if _, err := s.SetBearer(t.Context(), "work-mail", e.Revision, bad); err == nil {
			t.Fatal("a bearer token not in its form was taken", bad)
		}
	}
	if _, err := s.SetBearer(t.Context(), "work-mail", "stale", "token-2"); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	got, err := s.SetBearer(t.Context(), "work-mail", e.Revision, "token-2")
	if err != nil || got.Revision == e.Revision || !got.Enabled || !got.HasBearer || got.Rule("send") != RuleAsk || got.App != "notes" {
		t.Fatal("a new bearer token didn't keep the connection", got, err)
	}
	if len(sent) == 0 || sent[len(sent)-1] != "token-2" {
		t.Fatal("the server wasn't asked with the new token", sent)
	}
	listed, _ := json.Marshal(s.List(true))
	if strings.Contains(string(listed), "token-") {
		t.Fatal("a bearer token was listed")
	}
	if _, err := s.SetBearer(t.Context(), "nowhere", e.Revision, "token-3"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	api, ledger := added(t, paths.Account(t.TempDir()), described("https://ledger.example"), nil)
	if _, err := api.SetBearer(t.Context(), "ledger", ledger.Revision, "token-3"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("an api connection took a bearer token", err)
	}
}

// An app's default is the rule of every tool it names none for, those its server adds later too, under the owner's
// word still; a default of on is every tool's when the app names none.
func TestAnAppsDefaultRuleHoldsForToolsItDoesntName(t *testing.T) {
	s, account, transport := ownedStore(t)
	e, err := s.Add(t.Context(), "notes", mail("work-mail"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAppRules("notes", "work-mail", e.Revision, map[string]string{"read": RuleOn}, "maybe"); err == nil {
		t.Fatal("a default that is no rule was taken")
	}
	if err := s.SetAppRules("notes", "work-mail", "stale", nil, RuleOff); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if err := s.SetAppRules("notes", "work-mail", e.Revision, map[string]string{"read": RuleOn}, RuleOff); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRule("work-mail", e.Revision, "read", RuleAsk); err != nil {
		t.Fatal(err)
	}
	s.Close()
	again, err := Open(account, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	got := again.Owned("notes")[0]
	if got.AppDefault != RuleOff || got.AppRule("read") != RuleOn || got.Rule("read") != RuleAsk || got.Rule("send") != RuleOff || got.Rule("archive") != RuleOff {
		t.Fatal("an app's default didn't hold", got.AppDefault, got.AppRules, got.Rules)
	}
	if err := again.SetAppRules("notes", "work-mail", got.Revision, map[string]string{"send": RuleOff}, RuleOn); err != nil {
		t.Fatal(err)
	}
	got = again.Owned("notes")[0]
	if got.AppDefault != "" || len(got.AppRules) != 1 || got.AppRules["send"] != RuleOff || got.Rule("archive") != RuleOn || got.Rule("read") != RuleAsk {
		t.Fatal("a default of on didn't hold", got.AppDefault, got.AppRules)
	}
}
