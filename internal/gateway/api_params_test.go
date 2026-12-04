package gateway

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"skalet.app/skalet/internal/paths"
)

// mailer is a description whose parameters go by names a tool's input can't have, inside a body object, encoded, and
// with headers on every call made from the owner's inputs, one of them secret.
func mailer(base string) string {
	return `{"name":"Mail","api":{"baseUrl":"` + base + `/v1","headers":{"X-Tenant":"{tenant}","X-Key":"k-{api_key}"},"operations":[
	{"name":"send","method":"POST","path":"/send","params":[
	  {"name":"request_id","apiName":"X-Request-Id","in":"header","type":"string"},
	  {"name":"kind","apiName":"@odata.type","in":"body","type":"string","default":"#message"},
	  {"name":"year","apiName":"år","in":"body","type":"integer"},
	  {"name":"raw","in":"body","within":"message","type":"string","encoding":"base64","required":true},
	  {"name":"subject","in":"body","within":"message","type":"string"},
	  {"name":"note","apiName":"subject","in":"body","within":"meta","type":"string"},
	  {"name":"save","apiName":"saveToSentItems","in":"body","type":"boolean"}]},
	{"name":"share","method":"GET","path":"/shares/{link}/item","params":[
	  {"name":"link","in":"path","type":"string","required":true,"encoding":"base64url","prefix":"u!"},
	  {"name":"filter","apiName":"$filter","in":"query","type":"string"}]}]},
	"inputs":[{"name":"tenant","label":"Tenant"},{"name":"api_key","label":"Key","secret":true},{"name":"client_id","label":"Client ID"}],
	"auth":{"grant":"client","tokenUrl":"` + base + `/token","clientId":"{client_id}","tokenAuth":"none","clientPage":"https://mail.example/clients"}}`
}

func TestParametersGoByTheirNamesOnTheWire(t *testing.T) {
	var leaked atomic.Bool
	p := newProvider(t, func(r *http.Request) (int, string) {
		leaked.Store(leaked.Load() || r.Header.Get("X-Key") != "" || r.Header.Get("X-Tenant") != "")
		return 200, `{"access_token":"tok-1","expires_in":3600}`
	})
	var seen atomic.Pointer[http.Request]
	api := newLedger(t, func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r)
		_, _ = w.Write([]byte(`{}`))
	})
	description := strings.Replace(mailer(api.URL), `"tokenUrl":"`+api.URL+`/token"`, `"tokenUrl":"`+p.URL+`/token"`, 1)
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"tenant": "t1", "client_id": "cid"})
	if _, err := s.Call(t.Context(), "ledger", "share", json.RawMessage(`{"link":"https://x.example"}`), "reports", nil, e.Revision, nil); !errors.Is(err, errNotSent) || !strings.Contains(err.Error(), "fill in Key") || api.hits.Load() != 0 {
		t.Fatal("a call went without a header it takes", err)
	}
	e, err := s.SetInputs(t.Context(), "ledger", e.Revision, map[string]string{"api_key": "secret-key"})
	if err != nil {
		t.Fatal(err)
	}
	if listed, _ := json.Marshal(s.List(false)); strings.Contains(string(listed), "secret-key") || !strings.Contains(string(listed), "{api_key}") {
		t.Fatal("a header's credential showed", string(listed))
	}
	_, err = s.Call(t.Context(), "ledger", "send", json.RawMessage(`{"request_id":"r-1","year":2026,"raw":"hello","subject":"Hi","note":"n","save":true}`), "reports", nil, e.Revision, nil)
	r := seen.Load()
	var got map[string]any
	if err := json.Unmarshal([]byte(*api.body.Load()), &got); err != nil {
		t.Fatal(err)
	}
	want := `{"@odata.type":"#message","message":{"raw":"aGVsbG8=","subject":"Hi"},"meta":{"subject":"n"},"saveToSentItems":true,"år":2026}`
	if again, _ := json.Marshal(got); err != nil || string(again) != want || r.Header.Get("X-Request-Id") != "r-1" || r.Header.Get("X-Tenant") != "t1" ||
		r.Header.Get("X-Key") != "k-secret-key" || r.Header.Get("Authorization") != "Bearer tok-1" || leaked.Load() {
		t.Fatal("the call isn't by the parameters' names on the wire", string(again), r.Header, err)
	}
	link := "https://files.example/a b?x=1"
	if _, err := s.Call(t.Context(), "ledger", "share", json.RawMessage(`{"link":"`+link+`","filter":"name eq 'a'"}`), "reports", nil, e.Revision, nil); err != nil {
		t.Fatal(err)
	}
	r = seen.Load()
	if r.URL.EscapedPath() != "/v1/shares/u!"+base64.RawURLEncoding.EncodeToString([]byte(link))+"/item" || r.URL.Query().Get("$filter") != "name eq 'a'" || !strings.HasPrefix(r.URL.RawQuery, "%24filter=") {
		t.Fatal("not encoded as the description says", r.URL)
	}
	if leaked.Load() {
		t.Fatal("a header of the API's went to its token endpoint")
	}
}

func TestAFilledHeaderWithAControlCharacterNeverLeaves(t *testing.T) {
	api := newLedger(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	raw := json.RawMessage(mailer(api.URL))
	spec, err := parseSpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	c, err := spec.catalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Action: "call", Kind: "api", URL: api.URL + "/v1", API: raw, Fingerprint: c.Fingerprint, Tool: "share", Arguments: json.RawMessage(`{"link":"x"}`), Bearer: "tok"}
	for _, headers := range []map[string]string{{"X-Tenant": "t1", "X-Key": "k\r\nCookie: x"}, {"X-Tenant": "t1"}} {
		req.Headers = headers
		if _, err := API(t.Context(), req); !errors.Is(err, errNotSent) || api.hits.Load() != 0 {
			t.Fatal("a header that can't be sent was", headers, err)
		}
	}
	req.Headers = map[string]string{"X-Tenant": "t1", "X-Key": "k"}
	if _, err := API(t.Context(), req); err != nil || api.hits.Load() != 1 {
		t.Fatal(err)
	}
}

func TestWireNamesEncodingsAndHeadersAreHeldToWhatACallMaySend(t *testing.T) {
	good := mailer("https://mail.example")
	spec, err := parseSpec(json.RawMessage(good))
	if err != nil {
		t.Fatal(err)
	}
	if f := (Entry{Kind: "api", API: json.RawMessage(good)}).Form(); f == nil || f.ClientPage != "https://mail.example/clients" || f.Browser || spec.Auth.RedirectHost != "" {
		t.Fatal("the form lacks where the owner makes their client", f)
	}
	for name, change := range map[string][2]string{
		"a path parameter's apiName":  {`{"name":"link","in":"path"`, `{"name":"link","apiName":"l","in":"path"`},
		"a header that isn't a token": {`"apiName":"X-Request-Id"`, `"apiName":"år"`},
		"a reserved header":           {`"apiName":"X-Request-Id"`, `"apiName":"Cookie"`},
		"a header sent on every call": {`"apiName":"X-Request-Id"`, `"apiName":"x-tenant"`},
		"one query name twice": {`{"name":"filter","apiName":"$filter","in":"query","type":"string"}`,
			`{"name":"filter","apiName":"$filter","in":"query","type":"string"},{"name":"other","apiName":"$filter","in":"query","type":"string"}`},
		"one body name twice":          {`"apiName":"år"`, `"apiName":"saveToSentItems"`},
		"a query within an object":     {`"in":"query","type":"string"`, `"in":"query","within":"q","type":"string"`},
		"a body key that's an object":  {`"apiName":"år"`, `"apiName":"message"`},
		"an integer encoded":           {`"name":"year","apiName":"år","in":"body","type":"integer"`, `"name":"year","apiName":"år","in":"body","type":"integer","encoding":"base64"`},
		"a prefix without an encoding": {`"name":"subject","in":"body"`, `"name":"subject","prefix":"p","in":"body"`},
		"an encoding of its own":       {`"encoding":"base64"`, `"encoding":"hex"`},
		"a reserved header always":     {`"X-Tenant":"{tenant}"`, `"Authorization":"{tenant}"`},
		"the auth's header always":     {`"tokenAuth":"none"`, `"tokenAuth":"none","header":"x-tenant","prefix":""`},
		"a header twice":               {`"X-Key":"k-{api_key}"`, `"X-Key":"k-{api_key}","x-key":"{tenant}"`},
		"a header of no input":         {`"X-Key":"k-{api_key}"`, `"X-Key":"k-{key}"`},
		"a header with a control":      {`"X-Key":"k-{api_key}"`, `"X-Key":"k-\u0007"`},
		"too many headers always":      {`"X-Tenant":"{tenant}"`, `"A1":"a","A2":"a","A3":"a","A4":"a","A5":"a","A6":"a","A7":"a","A8":"a","A9":"a","B1":"a","B2":"a","B3":"a","B4":"a","B5":"a","B6":"a","B7":"a","B8":"a"`},
		"a redirect host alone":        {`"tokenAuth":"none"`, `"tokenAuth":"none","redirectHost":"localhost"`},
		"a redirect host of its own":   {`"tokenAuth":"none"`, `"tokenAuth":"none","redirectHost":"example.com","redirectPort":47823`},
		"a client page in plain HTTP":  {`"https://mail.example/clients"`, `"http://mail.example/clients"`},
		"a client page with a query":   {`"https://mail.example/clients"`, `"https://mail.example/clients?app=1"`},
	} {
		if !strings.Contains(good, change[0]) {
			t.Fatal(name, "changes nothing")
		}
		if _, err := parseSpec(json.RawMessage(strings.Replace(good, change[0], change[1], 1))); err == nil {
			t.Error(name, "was taken")
		}
	}
}
