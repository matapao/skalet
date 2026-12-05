package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/runtimes"
)

const heldTool = "gw___mail__send"

type heldFixture struct {
	s     *Server
	app   *apps.App
	sends *atomic.Int32
	fail  *atomic.Bool
	// slow, while set, keeps each call at the connector until the test closes it, or the call is cut.
	slow  *atomic.Pointer[chan struct{}]
	entry gateway.Entry
}

// newHeldFixture is a Skalet with an app installed, an enabled connector whose calls are counted, and held calls.
func newHeldFixture(t *testing.T) heldFixture {
	t.Helper()
	f := heldFixture{sends: &atomic.Int32{}, fail: &atomic.Bool{}, slow: &atomic.Pointer[chan struct{}]{}}
	store, err := gateway.Open(paths.Account(t.TempDir()), func(ctx context.Context, r gateway.Request) (json.RawMessage, error) {
		if r.Action == "call" {
			f.sends.Add(1)
			if slow := f.slow.Load(); slow != nil {
				select {
				case <-*slow:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			if f.fail.Load() {
				return nil, errors.New("the connection dropped")
			}
			return json.RawMessage(`{"content":[{"type":"text","text":"Sent"}]}`), nil
		}
		return json.Marshal(gateway.Catalog{Fingerprint: strings.Repeat("a", 64), Tools: []gateway.Tool{{Name: "send", Input: json.RawMessage(`{"type":"object"}`)}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	row, err := store.Add(t.Context(), "", gateway.Definition{ID: "mail", Kind: "http", URL: "https://example.invalid/mail"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Change(row.ID, row.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	f.entry = store.List(true)[0]
	m, err := apps.Open(t.Context(), apps.Options{Data: paths.Data(t.TempDir()), Version: "0.1.0", Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(context.Background()) })
	if f.app, err = m.Install(t.Context(), examples(t, "static-hello"), false); err != nil {
		t.Fatal(err)
	}
	hold, err := held.Open(filepath.Join(t.TempDir(), "held"))
	if err != nil {
		t.Fatal(err)
	}
	f.s = &Server{Apps: m, Connectors: store, Held: hold, Runtimes: runtimes.New(runtimes.Options{Account: paths.Account(t.TempDir())})}
	f.s.owner = &ownerTools{s: f.s}
	t.Cleanup(func() {
		store.Close() // cuts a send the test left at the connector
		f.s.heldSends.stop()
	})
	return f
}

// ended is call id once what came of its send is recorded.
func (f heldFixture) ended(t *testing.T, id string) held.Call {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c, err := f.s.Held.Wait(ctx, id)
	if err != nil {
		t.Fatal("the call's send didn't end", c.Status, err)
	}
	return c
}

// page sends a request to an app's page API, as its front passes it on.
func page(t *testing.T, h http.Handler, method, target, body string) (int, map[string]json.RawMessage) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), method, "/.skalet/host/held"+target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	var reply map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	return w.Code, reply
}

func callOf(t *testing.T, reply map[string]json.RawMessage) held.Call {
	t.Helper()
	var c held.Call
	if json.Unmarshal(reply["call"], &c) != nil || c.ID == "" {
		t.Fatal("no call in the reply")
	}
	return c
}

// A connector tool an app's turn gives mode ask is held when its agent calls it: the agent hears it was held and
// nothing went, and the app's page finds it under the turn's task. The same tool given plainly goes at once.
func TestAnAppsTurnHoldsTheCallsItAsksFor(t *testing.T) {
	f := newHeldFixture(t)
	app := f.app.ID()
	raw := []json.RawMessage{json.RawMessage(`{"name":"` + heldTool + `","mode":"ask"}`)}
	for _, refused := range []struct {
		app  string
		tool string
	}{{"", `{"name":"` + heldTool + `","mode":"ask"}`}, {app, `{"name":"static-hello__notes","mode":"ask"}`}} {
		if _, _, err := turnTools(refused.app, []json.RawMessage{json.RawMessage(refused.tool)}); err == nil {
			t.Fatalf("%q held %s", refused.app, refused.tool)
		}
	}
	names, ask, err := turnTools(app, raw)
	if _, held := ask[heldTool]; err != nil || len(names) != 1 || !held || ask[heldTool] != 0 {
		t.Fatal(names, ask, err)
	}
	grants, err := f.s.owner.selectTools(f.app.ID(), "report:7", names)
	if err != nil {
		t.Fatal(err)
	}
	holding(grants, ask, "report:7")
	call := func(grants map[string]toolSource, method, params string) string {
		t.Helper()
		result, failure := f.s.owner.call(t.Context(), "turn", &turnAccess{app: app, grants: grants}, &jsonrpc.Message{Method: method, Params: []byte(params)})
		if failure != nil {
			t.Fatal(failure)
		}
		data, _ := json.Marshal(result)
		return string(data)
	}
	if list := call(grants, "tools/list", "{}"); !strings.Contains(list, `"name":"`+heldTool+`"`) {
		t.Fatal("a held tool is not offered to the agent", list)
	}
	answer := call(grants, "tools/call", `{"name":"`+heldTool+`","arguments":{"to":"sample@example.invalid"}}`)
	if f.sends.Load() != 0 || !strings.Contains(answer, `"held":{"id":"`) || strings.Contains(answer, `"isError":true`) {
		t.Fatal("a held call went, or the agent didn't hear it was held", f.sends.Load(), answer)
	}
	calls := f.s.Held.List(app, "report:7")
	if len(calls) != 1 || calls[0].Status != held.Pending || calls[0].Connector != "mail" || calls[0].Name != "send" || string(calls[0].Arguments) != `{"to":"sample@example.invalid"}` {
		t.Fatal("the held call is not the app's, under its task", calls)
	}
	plain, err := f.s.owner.selectTools(f.app.ID(), "report:7", names)
	if err != nil {
		t.Fatal(err)
	}
	if answer := call(plain, "tools/call", `{"name":"`+heldTool+`","arguments":{}}`); f.sends.Load() != 1 || strings.Contains(answer, `"held"`) {
		t.Fatal("a tool given plainly was held", answer)
	}
}

// The page holds a call under its key once, sees it, and approves it from two tabs at once: it goes once, as the page
// approved it. Another app's page can neither see nor decide it, and a decline sends nothing.
func TestAnAppsPageDecidesItsHeldCalls(t *testing.T) {
	f := newHeldFixture(t)
	h := f.s.browserAPI(f.app)
	hold := `{"tool":"` + heldTool + `","arguments":{"to":"sample@example.invalid"},"folder":"report:7","key":"card:1"}`
	code, reply := page(t, h, "POST", "", hold)
	if code != 200 {
		t.Fatal(code, reply)
	}
	first := callOf(t, reply)
	if _, again := page(t, h, "POST", "", hold); callOf(t, again).ID != first.ID {
		t.Fatal("the same key held a second call")
	}
	if code, reply := page(t, h, "GET", "?folder=report:7", ""); code != 200 || !strings.Contains(string(reply["calls"]), first.ID) {
		t.Fatal("the page cannot see its held call", code)
	}
	other := installOther(t, f)
	if _, reply := page(t, f.s.browserAPI(other), "GET", "", ""); string(reply["calls"]) != "[]" {
		t.Fatal("another app's page sees this app's calls", string(reply["calls"]))
	}
	decide := `{"id":"` + first.ID + `","approve":true,"sent":{"to":"sample@example.invalid","body":"as the card showed it"}}`
	if code, _ := page(t, f.s.browserAPI(other), "POST", "/decision", decide); code != 404 {
		t.Fatal("another app's page decided this app's call", code)
	}
	var tabs sync.WaitGroup
	results := make(chan held.Call, 2)
	for range 2 {
		tabs.Go(func() {
			if code, reply := page(t, h, "POST", "/decision", decide); code == 200 {
				results <- callOf(t, reply)
			}
		})
	}
	tabs.Wait()
	close(results)
	for c := range results {
		if c.Status != held.Sent && c.Status != held.Sending {
			t.Fatal("an approval did not go", c.Status)
		}
	}
	got := f.ended(t, first.ID)
	if f.sends.Load() != 1 || got.Status != held.Sent || !strings.Contains(string(got.Sent), "as the card showed it") || !strings.Contains(string(got.Result), "Sent") {
		t.Fatal("an approval from two tabs did not go once, as approved", f.sends.Load(), got.Status)
	}
	_, reply = page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`)
	declined := callOf(t, reply)
	if code, reply := page(t, h, "POST", "/decision", `{"id":"`+declined.ID+`","approve":false}`); code != 200 || callOf(t, reply).Status != held.Declined || f.sends.Load() != 1 {
		t.Fatal("a decline sent the call", code)
	}
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+declined.ID+`","approve":true}`); code != 409 {
		t.Fatal("approved a declined call", code)
	}
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+declined.ID+`","approve":true,"note":"x"}`); code != 400 {
		t.Fatal("took a decision its schema refuses", code)
	}
}

// A send whose answer was lost is uncertain, and the person's word ends it without sending again; a call whose
// connector changed since it was held never leaves.
func TestAHeldCallThatMayHaveLeftIsNeverResent(t *testing.T) {
	f := newHeldFixture(t)
	h := f.s.browserAPI(f.app)
	_, reply := page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`)
	lost := callOf(t, reply)
	f.fail.Store(true)
	if _, reply := page(t, h, "POST", "/decision", `{"id":"`+lost.ID+`","approve":true}`); callOf(t, reply).Status != held.Sending || f.ended(t, lost.ID).Status != held.Uncertain || f.sends.Load() != 1 {
		t.Fatal("a send that lost its answer was not uncertain")
	}
	f.fail.Store(false)
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+lost.ID+`","approve":true}`); code != 200 || f.sends.Load() != 1 {
		t.Fatal("an uncertain call was sent again", code)
	}
	if code, reply := page(t, h, "POST", "/settle", `{"id":"`+lost.ID+`","arrived":false}`); code != 200 || callOf(t, reply).Status != held.NotSent || f.sends.Load() != 1 {
		t.Fatal("settling sent the call, or did not end it", code)
	}
	if code, _ := page(t, h, "POST", "/settle", `{"id":"`+lost.ID+`","arrived":true}`); code != 409 {
		t.Fatal("settled twice", code)
	}
	_, reply = page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`)
	changed := callOf(t, reply)
	if err := f.s.Connectors.Change(f.entry.ID, f.entry.Revision, false, false); err != nil {
		t.Fatal(err)
	}
	if _, reply := page(t, h, "POST", "/decision", `{"id":"`+changed.ID+`","approve":true}`); callOf(t, reply).Status != held.Sending || f.ended(t, changed.ID).Status != held.NotSent || f.sends.Load() != 1 {
		t.Fatal("a call left through a connector that changed")
	}
	if code, _ := page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`); code != 409 {
		t.Fatal("held a call of a connector that is off", code)
	}
}

func installOther(t *testing.T, f heldFixture) *apps.App {
	t.Helper()
	pkg := t.TempDir()
	if err := os.CopyFS(pkg, os.DirFS(examples(t, "static-hello"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "skalet.json"), []byte(`{"manifest":"app.v0","id":"other-page","name":"Other page","description":"Static fixture","version":"0.1.0","requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}},"open":"main"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	other, err := f.s.Apps.Install(t.Context(), pkg, false)
	if err != nil {
		t.Fatal(err)
	}
	return other
}
