package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/paths"
)

// described is a description of an API at base, with a static key and the operations a ledger might have.
func described(base string) string {
	return `{"name":"Ledger","description":"Accounts and contacts.","api":{"baseUrl":"` + base + `/v1","docs":"https://docs.example/ledger","omit":["iban"],
	"operations":[
	{"name":"list_contacts","title":"List contacts","description":"Contacts of a company.","method":"GET","path":"/companies/{company}/contacts/{kind}",
	 "params":[{"name":"kind","in":"path","type":"string","enum":["people","firms"],"default":"people"},
	           {"name":"tag","in":"query","type":"array","description":"Each tag."},{"name":"page","in":"query","type":"integer","default":1},
	           {"name":"X-Trace","in":"header","type":"string"}]},
	{"name":"add_contact","method":"POST","path":"/companies/{company}/contacts","params":[{"name":"name","in":"body","type":"string","required":true},{"name":"vip","in":"body","type":"boolean"}]},
	{"name":"remove_contact","method":"DELETE","path":"/contacts/{id}","params":[{"name":"id","in":"path","type":"integer","required":true}]},
	{"name":"export","method":"GET","path":"/export/{format}","write":true,"params":[{"name":"format","in":"path","type":"string","required":true}]}]},
	"inputs":[{"name":"company","label":"Company","pattern":"[a-z0-9-]+"},{"name":"api_key","label":"API key","secret":true}],
	"auth":{"header":"X-Api-Key","prefix":"","value":"{api_key}"}}`
}

func TestADescriptionIsHeldToItsSchemaAndWhatItCantSay(t *testing.T) {
	good := described("https://ledger.example")
	if _, err := parseSpec(json.RawMessage(good)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"plain http elsewhere": {`"https://ledger.example/v1"`, `"http://ledger.example/v1"`},
		"a query":              {`"https://ledger.example/v1"`, `"https://ledger.example/v1?x=1"`},
		"an unknown field":     {`"name":"Ledger"`, `"name":"Ledger","extra":1`},
		"an operation twice":   {`"name":"export"`, `"name":"add_contact"`},
		"a path param outside": {`/contacts/{id}`, `/contacts/id`},
		"a secret in a path":   {`/export/{format}"`, `/export/{format}/{api_key}"`},
		"an unknown in a path": {`/export/{format}"`, `/export/{format}/{nobody}"`},
		"a brace in a path":    {`/export/{format}"`, `/export/{format}}"`},
		"a credential header":  {`"name":"X-Trace"`, `"name":"Authorization"`},
		"the auth's header":    {`"name":"X-Trace"`, `"name":"x-api-key"`},
		"a body on a GET":      {`"name":"tag","in":"query"`, `"name":"tag","in":"body"`},
		"an enum of another":   {`"enum":["people","firms"]`, `"enum":["people",2]`},
		"a default of another": {`"default":1`, `"default":"one"`},
		"a value and a grant":  {`"value":"{api_key}"`, `"value":"{api_key}","grant":"client"`},
		"an unknown input":     {`"value":"{api_key}"`, `"value":"{key}"`},
		"a grant without more": {`"value":"{api_key}"`, `"grant":"code","tokenUrl":"https://ledger.example/token"`},
		"Skalet's own port": {`"value":"{api_key}"`, `"grant":"code","tokenUrl":"https://ledger.example/token","authorizationUrl":"https://ledger.example/auth",` +
			`"clientId":"{company}","redirectPort":4100`},
		"a plain secret":       {`"value":"{api_key}"`, `"grant":"client","tokenUrl":"https://ledger.example/token","clientId":"x","clientSecret":"company"`},
		"a pattern not Go's":   {`"pattern":"[a-z0-9-]+"`, `"pattern":"(?<=a)b"`},
		"an unbounded string":  {`"Contacts of a company."`, `"` + strings.Repeat("x", 4001) + `"`},
		"an operation's chars": {`"name":"export"`, `"name":"Export"`},
	} {
		if !strings.Contains(good, change[0]) {
			t.Fatal(name, "changes nothing")
		}
		if _, err := parseSpec(json.RawMessage(strings.Replace(good, change[0], change[1], 1))); err == nil {
			t.Error(name, "was taken")
		}
	}
	if _, err := parseSpec(json.RawMessage(`{"name":"x","api":{"baseUrl":"https://x.example","operations":[]},"pad":"` + strings.Repeat(" ", MaxDescription) + `"}`)); err == nil {
		t.Error("a description past its size was taken")
	}
}

func TestADescriptionsOperationsAreItsTools(t *testing.T) {
	raw := json.RawMessage(described("https://ledger.example"))
	spec, err := parseSpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	c, err := spec.catalog(raw)
	if err != nil || len(c.Tools) != 4 || !strings.Contains(c.Instructions, "Accounts and contacts.") || !strings.Contains(c.Instructions, "docs.example") {
		t.Fatal(c, err)
	}
	hints := map[string]struct {
		ReadOnlyHint, DestructiveHint bool
		Title                         string
	}{}
	for _, tool := range c.Tools {
		var h struct {
			ReadOnlyHint, DestructiveHint bool
			Title                         string
		}
		if err := json.Unmarshal(tool.Annotations, &h); err != nil {
			t.Fatal(err)
		}
		hints[tool.Name] = h
	}
	if !hints["list_contacts"].ReadOnlyHint || hints["list_contacts"].Title != "List contacts" || hints["add_contact"].ReadOnlyHint || hints["add_contact"].DestructiveHint ||
		!hints["remove_contact"].DestructiveHint || hints["export"].ReadOnlyHint {
		t.Fatal("wrong hints", hints)
	}
	var schema struct {
		Required   []string
		Additional bool `json:"additionalProperties"`
		Properties map[string]struct {
			Type    string
			Enum    []string
			Default any
		}
	}
	if err := json.Unmarshal(c.Tools[0].Input, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Additional || len(schema.Required) != 0 || schema.Properties["kind"].Default != "people" || len(schema.Properties["kind"].Enum) != 2 || schema.Properties["tag"].Type != "array" {
		t.Fatal("wrong input schema", string(c.Tools[0].Input))
	}
	if err := json.Unmarshal(c.Tools[1].Input, &schema); err != nil || len(schema.Required) != 1 || schema.Required[0] != "name" {
		t.Fatal("a required parameter isn't", string(c.Tools[1].Input))
	}
	// the same description, its keys in another order and spaced otherwise, is the same catalog; any change is another
	var again map[string]any
	_ = json.Unmarshal(raw, &again)
	reordered, _ := json.MarshalIndent(again, "", "   ")
	same, _ := spec.catalog(reordered)
	changed := json.RawMessage(strings.Replace(string(raw), "Accounts and contacts.", "Accounts.", 1))
	other, _ := spec.catalog(changed)
	if same.Fingerprint != c.Fingerprint || other.Fingerprint == c.Fingerprint {
		t.Fatal("the fingerprint isn't the description's")
	}
}

// ledger is an API that answers each request with what handle says, and keeps the last one.
type ledger struct {
	*httptest.Server
	hits atomic.Int32
	last atomic.Pointer[http.Request]
	body atomic.Pointer[string]
}

func newLedger(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *ledger {
	t.Helper()
	l := &ledger{}
	l.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.hits.Add(1)
		data, _ := io.ReadAll(r.Body)
		text := string(data)
		l.body.Store(&text)
		l.last.Store(r)
		handle(w, r)
	}))
	t.Cleanup(l.Close)
	return l
}

// added is an api connector in a new store, its inputs filled and turned on.
func added(t *testing.T, account paths.Account, description string, values map[string]string) (*Store, Entry) {
	t.Helper()
	s, err := Open(account, TransportRequest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	e, err := s.Add(t.Context(), "", Definition{ID: "ledger", Kind: "api", API: json.RawMessage(description)}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(values) > 0 {
		if e, err = s.SetInputs(t.Context(), "ledger", e.Revision, values); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Change("ledger", e.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	return s, s.List(true)[0]
}

func TestAnAPICallIsItsOperationsRequest(t *testing.T) {
	const key = "fixture-ledger-key"
	api := newLedger(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/export/csv":
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"no such contact","iban":"NO00"}`))
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`plain words`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"contacts":[{"name":"A","iban":"NO93","bank":{"iban":"x","bic":"y"}}],"next":null}`))
		}
	})
	account := paths.Account(t.TempDir())
	s, e := added(t, account, described(api.URL), map[string]string{"company": "acme", "api_key": key})
	listed, _ := json.Marshal(s.List(false))
	if !e.HasSignIn || strings.Contains(string(listed), key) || !strings.Contains(string(listed), `"acme"`) || e.URL != api.URL+"/v1" {
		t.Fatal("the entry shows a secret, or not what it should", string(listed))
	}
	if sealed, err := os.ReadFile(filepath.Join(string(account), "gateway", "connections")); err != nil || len(sealed) == 0 {
		t.Fatal("the inputs weren't kept", err)
	}
	call := func(tool, args string) (map[string]any, error) {
		raw, err := s.Call(t.Context(), "ledger", tool, json.RawMessage(args), "reports", nil, e.Revision, nil)
		var result map[string]any
		_ = json.Unmarshal(raw, &result)
		return result, err
	}
	result, err := call("list_contacts", `{"tag":["a b","c/d"],"X-Trace":"t-1"}`)
	r := api.last.Load()
	if err != nil || r.URL.EscapedPath() != "/v1/companies/acme/contacts/people" || r.URL.RawQuery != "tag=a+b&tag=c%2Fd&page=1" ||
		r.Header.Get("X-Api-Key") != key || r.Header.Get("Authorization") != "" || r.Header.Get("X-Trace") != "t-1" {
		t.Fatal("the request isn't the operation's", r.URL, r.Header, err)
	}
	text, _ := json.Marshal(result)
	if result["isError"] != false || strings.Contains(string(text), "iban") || strings.Contains(string(text), "NO93") || result["structuredContent"] == nil || !strings.Contains(string(text), `\"bic\":\"y\"`) {
		t.Fatal("the answer isn't the API's without its omitted fields", string(text))
	}
	result, err = call("export", `{"format":"a/../b c;d!*%21"}`)
	if err != nil || api.last.Load().URL.EscapedPath() != "/v1/export/a%2F..%2Fb%20c%3Bd!*%2521" || result["isError"] != false {
		t.Fatal("a path parameter wasn't one segment", api.last.Load().URL.EscapedPath(), err)
	}
	result, err = call("add_contact", `{"name":"Ada","vip":true}`)
	if err != nil || *api.body.Load() != `{"name":"Ada","vip":true}` || api.last.Load().Header.Get("Content-Type") != "application/json" || result["isError"] != false || result["structuredContent"] != nil {
		t.Fatal("the body isn't the operation's", *api.body.Load(), result, err)
	}
	result, err = call("remove_contact", `{"id":7}`)
	text, _ = json.Marshal(result)
	if err != nil || result["isError"] != true || !strings.Contains(string(text), "404 Not Found") || !strings.Contains(string(text), "no such contact") || strings.Contains(string(text), "NO00") {
		t.Fatal("an error status isn't an error result", string(text), err)
	}
	hits := api.hits.Load()
	result, err = call("export", `{"format":"csv"}`)
	text, _ = json.Marshal(result)
	if err != nil || result["isError"] != true || !strings.Contains(string(text), "302") || api.hits.Load() != hits+1 {
		t.Fatal("a redirect was followed", string(text), err)
	}
	for _, refused := range []string{`{"page":"two"}`, `{"kind":"robots"}`, `{"other":1}`, `{"X-Trace":"a\r\nCookie: x"}`, `{"kind":".."}`} {
		_, err = call("list_contacts", refused)
		if !errors.Is(err, errNotSent) || errors.Is(err, ErrNoReply) || api.hits.Load() != hits+1 {
			t.Fatal("arguments the operation doesn't take were sent", refused, err)
		}
	}
	api.Close()
	if _, err := call("list_contacts", `{}`); !errors.Is(err, ErrNoReply) {
		t.Fatal("a call that may have left isn't said to", err)
	}
}

func TestAnAPIsAnswerIsBoundedAndItsCallsAMinute(t *testing.T) {
	big := strings.Repeat("x", appdoor.MaxPacket+1)
	api := newLedger(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "9" {
			_, _ = w.Write([]byte(big))
			return
		}
		_, _ = w.Write([]byte(`[1,2]`))
	})
	description := strings.Replace(described(api.URL), `"omit":["iban"]`, `"perMinute":2`, 1)
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"company": "acme", "api_key": "k"})
	if _, err := s.Call(t.Context(), "ledger", "list_contacts", json.RawMessage(`{"page":9}`), "reports", nil, e.Revision, nil); !errors.Is(err, ErrNoReply) {
		t.Fatal("an answer past a packet was released", err)
	}
	raw, err := s.Call(t.Context(), "ledger", "list_contacts", json.RawMessage(`{}`), "reports", nil, e.Revision, nil)
	if err != nil || !strings.Contains(string(raw), `"text":"[1,2]"`) || strings.Contains(string(raw), "structuredContent") {
		t.Fatal("a JSON array isn't text alone", string(raw), err)
	}
	hits := api.hits.Load()
	if _, err := s.Call(t.Context(), "ledger", "list_contacts", json.RawMessage(`{}`), "reports", nil, e.Revision, nil); !errors.Is(err, errNotSent) || api.hits.Load() != hits {
		t.Fatal("a call past the API's calls a minute was sent", err)
	}
}

func TestAnAPIsInputsAreTheOwners(t *testing.T) {
	account := paths.Account(t.TempDir())
	s, e := added(t, account, described("https://ledger.example"), nil)
	if e.HasSignIn || e.Filled != nil {
		t.Fatal("a connector without its inputs is signed in")
	}
	for _, refused := range []map[string]string{{"company": "Not A Slug"}, {"nobody": "x"}, {"api_key": "a\nb"}, {"api_key": strings.Repeat("k", inputMax+1)}} {
		if _, err := s.SetInputs(t.Context(), "ledger", e.Revision, refused); err == nil {
			t.Fatal("took", refused)
		}
	}
	if _, err := s.SetInputs(t.Context(), "ledger", "stale", map[string]string{"company": "acme"}); !errors.Is(err, ErrChanged) {
		t.Fatal("took inputs from a stale view", err)
	}
	next, err := s.SetInputs(t.Context(), "ledger", e.Revision, map[string]string{"company": "acme", "api_key": "secret-1"})
	if err != nil || next.Revision == e.Revision || !next.HasSignIn || len(next.Filled) != 2 || next.Values["api_key"] != "" || next.Values["company"] != "acme" {
		t.Fatal("the inputs weren't kept as they should", next, err)
	}
	// a secret not named keeps its value; an empty one clears it
	kept, err := s.SetInputs(t.Context(), "ledger", next.Revision, map[string]string{"company": "other"})
	if err != nil || !kept.HasSignIn || kept.Values["company"] != "other" {
		t.Fatal(kept, err)
	}
	cleared, err := s.SetInputs(t.Context(), "ledger", kept.Revision, map[string]string{"api_key": ""})
	if err != nil || cleared.HasSignIn || len(cleared.Filled) != 1 {
		t.Fatal(cleared, err)
	}
	if err := s.SignOut(t.Context(), "ledger", "stale"); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	s.Close()
	again, err := Open(account, TransportRequest)
	if err != nil || again.List(false)[0].Values["company"] != "other" {
		t.Fatal("the inputs weren't kept across a restart", err)
	}
	again.Close()
}
