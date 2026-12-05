package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/schemas"
)

// A held tool's wait is seconds, only with mode ask, and never longer than an agent's call may wait for its answer.
func TestAHeldToolsWaitIsBounded(t *testing.T) {
	f := newHeldFixture(t)
	app := f.app.ID()
	_, ask, err := turnTools(app, []json.RawMessage{json.RawMessage(`{"name":"` + heldTool + `","mode":"ask","wait":30}`)})
	if err != nil || ask[heldTool] != 30*time.Second {
		t.Fatal(ask, err)
	}
	if _, ask, _ := turnTools(app, []json.RawMessage{json.RawMessage(`{"name":"` + heldTool + `","mode":"ask","wait":86400}`)}); ask[heldTool] != functionWait {
		t.Fatal("a held call waits longer than its agent's call does", ask[heldTool])
	}
	if _, _, err := turnTools(app, []json.RawMessage{json.RawMessage(`{"name":"` + heldTool + `","wait":30}`)}); err == nil {
		t.Fatal("a call that isn't held waits for the person")
	}
	for wait, ok := range map[string]bool{"600": true, "0": false, "601": false, "1.5": false} {
		turn := `{"runtime":"codex","prompt":"Draft it.","tools":[{"name":"` + heldTool + `","mode":"ask","wait":` + wait + `}]}`
		if _, err := schemas.Parse("assistant-turn", []byte(turn)); (err == nil) != ok {
			t.Fatal("a turn's schema took the wrong wait", wait, err)
		}
	}
}

// A held call that waits answers its agent with the person's decision: what the connector answered once it went, a
// decline, a send whose answer was lost (not to be repeated), or one that never left; without a decision in time, or
// once the turn ends, the agent hears it is held, and the page still decides it.
func TestAHeldCallThatWaitsAnswersWithTheDecision(t *testing.T) {
	f := newHeldFixture(t)
	app, h := f.app.ID(), f.s.browserAPI(f.app)
	grants, err := f.s.owner.selectTools(f.app.ID(), "report:7", []string{heldTool})
	if err != nil {
		t.Fatal(err)
	}
	holding(grants, map[string]time.Duration{heldTool: time.Minute}, "report:7")
	ask := func(ctx context.Context, grants map[string]toolSource) <-chan string {
		answer := make(chan string, 1)
		go func() {
			result, _ := f.s.owner.call(ctx, "turn", &turnAccess{app: app, grants: grants}, &jsonrpc.Message{Method: "tools/call", Params: []byte(`{"name":"` + heldTool + `","arguments":{"to":"sample@example.invalid"}}`)})
			data, _ := json.Marshal(result)
			answer <- string(data)
		}()
		return answer
	}
	pending := func() held.Call {
		t.Helper()
		for range 500 {
			for _, c := range f.s.Held.List(app, "report:7") {
				if c.Status == held.Pending {
					return c
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the agent's call was not held")
		return held.Call{}
	}
	for _, step := range []struct {
		decision, want string
		fail           bool
	}{
		{`"approve":true`, `"text":"Sent"`, false},
		{`"approve":false`, "declined this call", false},
		{`"approve":true`, "Don't repeat it", true},
	} {
		f.fail.Store(step.fail)
		answer := ask(t.Context(), grants)
		c := pending()
		if code, _ := page(t, h, "POST", "/decision", `{"id":"`+c.ID+`",`+step.decision+`}`); code != 200 {
			t.Fatal("the page couldn't decide", code)
		}
		if got := <-answer; !strings.Contains(got, step.want) || strings.Contains(got, `"held"`) {
			t.Fatal("the agent didn't hear the decision", step.decision, got)
		}
	}
	f.fail.Store(false)

	grants[heldTool] = toolSource{revision: grants[heldTool].revision, folder: "report:7", hold: true, wait: 20 * time.Millisecond}
	if got := <-ask(t.Context(), grants); !strings.Contains(got, `"held":{"id":"`) {
		t.Fatal("a call nobody decided in time didn't say it is held", got)
	}
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+pending().ID+`","approve":false}`); code != 200 {
		t.Fatal("the page couldn't decide a call its agent stopped waiting for", code)
	}
	grants[heldTool] = toolSource{revision: grants[heldTool].revision, folder: "report:7", hold: true, wait: time.Minute}
	ended, end := context.WithCancel(t.Context())
	answer := ask(ended, grants)
	c := pending()
	end()
	if got := <-answer; !strings.Contains(got, `"held":{"id":"`+c.ID) {
		t.Fatal("a call outlived its turn", got)
	}
	sends := f.sends.Load()
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+c.ID+`","approve":true}`); code != 200 || f.ended(t, c.ID).Status != held.Sent || f.sends.Load() != sends+1 {
		t.Fatal("the page couldn't decide a call whose turn ended")
	}
}
