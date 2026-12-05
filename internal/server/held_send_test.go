package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/jsonrpc"
)

// atConnector waits until n calls reached the connector.
func (f heldFixture) atConnector(t *testing.T, n int32) {
	t.Helper()
	for range 500 {
		if f.sends.Load() >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the call never reached the connector", f.sends.Load())
}

// listed is call id as the app's page reads it in its calls.
func listed(t *testing.T, h http.Handler, id string) held.Call {
	t.Helper()
	code, reply := page(t, h, "GET", "", "")
	var calls []held.Call
	if code != 200 || json.Unmarshal(reply["calls"], &calls) != nil {
		t.Fatal("the page couldn't read its calls", code)
	}
	for _, c := range calls {
		if c.ID == id {
			return c
		}
	}
	t.Fatal("the page doesn't see its call", id)
	return held.Call{}
}

// An approval answers at once, with the call sending, while the connector still has it, and the page's request may
// end then: the send goes on. Approving again sends nothing more, a decline is too late, the turn waiting for the call
// hears the connector's answer, and the page reads the call again to see it sent.
func TestAnApprovalAnswersBeforeTheCallGoes(t *testing.T) {
	f := newHeldFixture(t)
	app, h := f.app.ID(), f.s.browserAPI(f.app)
	grants, err := f.s.owner.selectTools(app, "report:7", []string{heldTool})
	if err != nil {
		t.Fatal(err)
	}
	holding(grants, map[string]time.Duration{heldTool: time.Minute}, "report:7")
	answer := make(chan string, 1)
	go func() {
		result, _ := f.s.owner.call(t.Context(), "turn", &turnAccess{app: app, grants: grants}, &jsonrpc.Message{Method: "tools/call", Params: []byte(`{"name":"` + heldTool + `","arguments":{"to":"sample@example.invalid"}}`)})
		data, _ := json.Marshal(result)
		answer <- string(data)
	}()
	var c held.Call
	for range 500 {
		if calls := f.s.Held.List(app, "report:7"); len(calls) == 1 {
			c = calls[0]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if c.Status != held.Pending {
		t.Fatal("the agent's call was not held", c.Status)
	}

	release := make(chan struct{})
	f.slow.Store(&release)
	asked, leave := context.WithCancel(t.Context())
	replied := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(asked, "POST", "/.skalet/host/held/decision", strings.NewReader(`{"id":"`+c.ID+`","approve":true}`))
		r.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, r)
		replied <- w
	}()
	var w *httptest.ResponseRecorder
	select {
	case w = <-replied:
	case <-time.After(10 * time.Second):
		t.Fatal("the approval waited for the connector")
	}
	var reply struct{ Call held.Call }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Call.ID != c.ID || reply.Call.Status != held.Sending || reply.Call.DecidedAt == nil {
		t.Fatal("the approval didn't answer with the call sending", w.Code, w.Body.String())
	}
	f.atConnector(t, 1)
	leave() // the page closes while the connector has the call

	if code, reply := page(t, h, "POST", "/decision", `{"id":"`+c.ID+`","approve":false}`); code != 409 || callOf(t, reply).Status != held.Sending {
		t.Fatal("a decline after the approval was taken", code)
	}
	if code, reply := page(t, h, "POST", "/decision", `{"id":"`+c.ID+`","approve":true}`); code != 200 || callOf(t, reply).Status != held.Sending {
		t.Fatal("approving again didn't answer with the call on its way", code)
	}
	if got := listed(t, h, c.ID); got.Status != held.Sending {
		t.Fatal("the page doesn't read its call sending", got.Status)
	}
	select {
	case got := <-answer:
		t.Fatal("the turn heard of its call before the connector answered", got)
	default:
	}
	close(release)
	if got := <-answer; !strings.Contains(got, `"text":"Sent"`) {
		t.Fatal("the waiting turn didn't hear the connector's answer", got)
	}
	if got := listed(t, h, c.ID); got.Status != held.Sent || !strings.Contains(string(got.Result), `"text":"Sent"`) || f.sends.Load() != 1 {
		t.Fatal("the call didn't go once, its request ended", got.Status, f.sends.Load())
	}
}

// Skalet stopping cuts a held call on its way, and waits for what came of it, uncertain, as it may have arrived. An
// approval while it stops is refused, and the call waits for the person; a decline, which sends nothing, is taken.
func TestStoppingWaitsForTheHeldCallsOnTheirWay(t *testing.T) {
	f := newHeldFixture(t)
	h := f.s.browserAPI(f.app)
	hold := func() held.Call {
		t.Helper()
		_, reply := page(t, h, "POST", "", `{"tool":"`+heldTool+`","arguments":{}}`)
		return callOf(t, reply)
	}
	going, waiting, declined := hold(), hold(), hold()
	never := make(chan struct{}) // only Skalet stopping ends this send
	f.slow.Store(&never)
	if code, reply := page(t, h, "POST", "/decision", `{"id":"`+going.ID+`","approve":true}`); code != 200 || callOf(t, reply).Status != held.Sending {
		t.Fatal("the approval didn't answer at once", code)
	}
	f.atConnector(t, 1)

	f.s.shutdown(t.Context())
	if got, _ := f.s.Held.Get(going.ID); got.Status != held.Uncertain {
		t.Fatal("Skalet stopped before it recorded what came of the send it cut", got.Status)
	}
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+waiting.ID+`","approve":true}`); code != http.StatusServiceUnavailable {
		t.Fatal("an approval was taken while Skalet stops", code)
	}
	if got, _ := f.s.Held.Get(waiting.ID); got.Status != held.Pending || f.sends.Load() != 1 {
		t.Fatal("an approval refused while Skalet stops left the call", got.Status, f.sends.Load())
	}
	if code, reply := page(t, h, "POST", "/decision", `{"id":"`+declined.ID+`","approve":false}`); code != 200 || callOf(t, reply).Status != held.Declined {
		t.Fatal("a decline wasn't taken while Skalet stops", code)
	}
}
