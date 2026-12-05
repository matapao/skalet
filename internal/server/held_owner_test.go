package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/jsonrpc"
)

// asOwner sends the owner's request to one of their launcher handlers, as the launcher's owner gate passes it on.
func asOwner(t *testing.T, h http.HandlerFunc, target, body string) (int, map[string]json.RawMessage) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), "POST", target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if id, ok := strings.CutPrefix(target, "/api/connectors/"); ok {
		r.SetPathValue("id", strings.TrimSuffix(id, "/rules"))
	}
	w := httptest.NewRecorder()
	h(w, r)
	var reply map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	return w.Code, reply
}

func (f heldFixture) rule(t *testing.T, rule string) {
	t.Helper()
	if code, _ := asOwner(t, f.s.connectionRule, "/api/connectors/mail/rules", `{"revision":"`+f.entry.Revision+`","tool":"send","rule":"`+rule+`"}`); code != 204 {
		t.Fatal("the owner's rule was not set", rule, code)
	}
}

// The owner's rule off offers a tool to no one: no grant, no call, no hold.
func TestAToolTheOwnerTurnedOffGoesNowhere(t *testing.T) {
	f := newHeldFixture(t)
	f.rule(t, gateway.RuleOff)
	if _, err := f.s.owner.selectTools(f.app.ID(), "", []string{heldTool}); err == nil {
		t.Fatal("an app's turn was granted a tool the owner turned off")
	}
	if _, err := f.s.dispatchConnector(t.Context(), f.app.ID(), "", heldTool, json.RawMessage(`{}`), "", nil); err == nil {
		t.Fatal("a page called a tool the owner turned off")
	}
	if code, _ := page(t, f.s.browserAPI(f.app), "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`); code != 409 {
		t.Fatal("a page held a call of a tool the owner turned off", code)
	}
	if f.sends.Load() != 0 {
		t.Fatal("a call went")
	}
}

// The owner's rule ask holds every call of the tool for them, a turn's plain grant included, with its task; the app's
// page can't decide it, the owner's Door does, once; and a call the app held before the rule tightened becomes theirs.
func TestTheOwnersAskIsDecidedInSkaletAlone(t *testing.T) {
	f := newHeldFixture(t)
	door, err := appdoor.Open(filepath.Join(t.TempDir(), "door.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.s.Door = door
	h := f.s.browserAPI(f.app)
	_, reply := page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{"to":"early"}}`)
	early := callOf(t, reply)
	f.rule(t, gateway.RuleAsk)

	grants, err := f.s.owner.selectTools(f.app.ID(), "report:7", []string{heldTool})
	if err != nil {
		t.Fatal(err)
	}
	result, _ := f.s.owner.call(t.Context(), "turn", &turnAccess{app: f.app.ID(), grants: grants}, &jsonrpc.Message{Method: "tools/call", Params: []byte(`{"name":"` + heldTool + `","arguments":{"to":"sample@example.invalid"}}`)})
	answer, _ := json.Marshal(result)
	calls := f.s.Held.List(f.app.ID(), "report:7")
	if f.sends.Load() != 0 || !strings.Contains(string(answer), `"held"`) || len(calls) != 1 || !calls[0].Owner {
		t.Fatal("a turn's plain grant went past the owner's ask", f.sends.Load(), string(answer))
	}
	held1 := calls[0]
	for _, path := range []string{"/decision", "/settle"} {
		body := `{"id":"` + held1.ID + `","approve":true}`
		if path == "/settle" {
			body = `{"id":"` + held1.ID + `","arrived":true}`
		}
		if code, _ := page(t, h, "POST", path, body); code != 403 {
			t.Fatal("the app's page decided the owner's call", path, code)
		}
	}
	if code, reply := page(t, h, "POST", "/decision", `{"id":"`+early.ID+`","approve":true}`); code != 409 || !callOf(t, reply).Owner || f.sends.Load() != 0 {
		t.Fatal("a call the app held went past the owner's new ask", code)
	}
	rec := httptest.NewRecorder()
	f.s.doorPanel(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/api/launcher/door", nil))
	if rec.Header().Get("X-Skalet-Pending") != "2" || !strings.Contains(rec.Body.String(), `data-held="approve" data-id="`+held1.ID+`"`) {
		t.Fatal("the Door doesn't show the owner their held calls", rec.Header().Get("X-Skalet-Pending"))
	}
	if code, _ := asOwner(t, f.s.ownerDecision, "/api/held/decision", `{"id":"`+held1.ID+`","approve":true,"sent":{}}`); code != 400 {
		t.Fatal("the owner's approval changed what goes", code)
	}
	code, reply := asOwner(t, f.s.ownerDecision, "/api/held/decision", `{"id":"`+held1.ID+`","approve":true}`)
	if code != 200 || callOf(t, reply).Status != held.Sending || f.ended(t, held1.ID).Status != held.Sent || f.sends.Load() != 1 {
		t.Fatal("the owner's approval didn't send the call once", code)
	}
	if code, _ := asOwner(t, f.s.ownerDecision, "/api/held/decision", `{"id":"`+held1.ID+`","approve":true}`); code != 200 || f.sends.Load() != 1 {
		t.Fatal("approving again sent it again", code)
	}
	_, reply = page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`)
	pagesCall := callOf(t, reply)
	if code, _ := asOwner(t, f.s.ownerDecision, "/api/held/decision", `{"id":"`+pagesCall.ID+`","approve":true}`); code != 200 || f.ended(t, pagesCall.ID).Status != held.Sent {
		t.Fatal("the owner couldn't decide a page's call their rule held", code)
	}
	f.rule(t, gateway.RuleOn)
	_, reply = page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`)
	appHeld := callOf(t, reply)
	if code, _ := asOwner(t, f.s.ownerDecision, "/api/held/decision", `{"id":"`+appHeld.ID+`","approve":true}`); code != 404 {
		t.Fatal("the owner decided a call that is the app's page's", code)
	}
	f.rule(t, gateway.RuleOff)
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+appHeld.ID+`","approve":true}`); code != 200 || f.ended(t, appHeld.ID).Status != held.NotSent || f.sends.Load() != 2 {
		t.Fatal("a call left through a tool the owner turned off since it was held")
	}
	// Skalet's own turn's call, which the Door reviews when it goes unheld, goes once the owner approves it, without
	// the Door asking them again.
	f.rule(t, gateway.RuleAsk)
	if _, err := f.s.owner.call(t.Context(), "own", &turnAccess{}, &jsonrpc.Message{Method: "tools/call", Params: []byte(`{"name":"` + heldTool + `","arguments":{}}`)}); err != nil {
		t.Fatal(err)
	}
	own := f.s.Held.List(skaletCaller, "")
	if len(own) != 1 {
		t.Fatal("Skalet's own call wasn't held for the owner", own)
	}
	if code, _ := asOwner(t, f.s.ownerDecision, "/api/held/decision", `{"id":"`+own[0].ID+`","approve":true}`); code != 200 {
		t.Fatal("the owner couldn't approve Skalet's own call", code)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if c, err := f.s.Held.Wait(ctx, own[0].ID); err != nil || c.Status != held.Sent || f.sends.Load() != 3 {
		t.Fatal("the Door asked the owner again for a call they approved, or it didn't go", c.Status, f.sends.Load())
	}
}
