package server

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
)

// streamTimes makes a test's streams speak often, and puts them back after it.
func streamTimes(t *testing.T, every time.Duration) {
	t.Helper()
	progress, list, keep := progressEvery, listEvery, keepAliveEvery
	progressEvery, listEvery, keepAliveEvery = every, every, every
	t.Cleanup(func() { progressEvery, listEvery, keepAliveEvery = progress, list, keep })
}

// events reads an event stream's messages and comments, one a line, until it ends.
func events(body io.Reader) <-chan string {
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		scan := bufio.NewScanner(body)
		for scan.Scan() {
			if line := scan.Text(); strings.HasPrefix(line, "data: ") || strings.HasPrefix(line, ":") {
				lines <- line
			}
		}
	}()
	return lines
}

// next is the first line that holds want, within a few seconds.
func next(t *testing.T, lines <-chan string, want string) string {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatal("the stream ended before", want)
			}
			if strings.Contains(line, want) {
				return line
			}
		case <-deadline:
			t.Fatal("no", want)
		}
	}
}

// A turn's agent hears what it asks progress for still going, then its answer, as events, and as JSON when it asked
// for none; a call it cancels stops; a GET stream tells it when what it may call has changed, keeps alive, and ends
// with its turn.
func TestATurnsAgentHearsItsCallsGoAndWhatItMayCallChange(t *testing.T) {
	streamTimes(t, 10*time.Millisecond)
	f := newHeldFixture(t)
	app, h := f.app.ID(), f.s.browserAPI(f.app)
	o := f.s.owner
	grants, err := o.selectTools(app, "report:7", []string{heldTool})
	if err != nil {
		t.Fatal(err)
	}
	holding(grants, map[string]time.Duration{heldTool: time.Minute}, "report:7")
	_, capability := o.watch(t.Context(), "turn-1", app, grants)
	defer o.release("turn-1")
	server := httptest.NewServer(o)
	defer server.Close()
	type reply struct {
		code   int
		header http.Header
		body   io.Reader
	}
	send := func(ctx context.Context, method, body, accept string) reply {
		t.Helper()
		r, _ := http.NewRequestWithContext(ctx, method, server.URL+"?turn=turn-1", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+capability)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", accept)
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		return reply{response.StatusCode, response.Header, response.Body}
	}
	both := "application/json, text/event-stream"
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
	listed := send(t.Context(), "POST", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`, both)
	if body, _ := io.ReadAll(listed.body); listed.header.Get("Content-Type") != "application/json" || !strings.Contains(string(body), `"listChanged":true`) {
		t.Fatal("a request that asked for no progress wasn't answered as JSON, or the server didn't say its list changes", string(body))
	}

	const call = `"method":"tools/call","params":{"name":"` + heldTool + `","arguments":{"to":"sample@example.invalid"}`
	going := send(t.Context(), "POST", `{"jsonrpc":"2.0","id":2,`+call+`,"_meta":{"progressToken":"p-1"}}}`, both)
	if going.header.Get("Content-Type") != "text/event-stream" {
		t.Fatal("a call that asked for progress wasn't answered as events", going.header)
	}
	lines := events(going.body)
	first, second := next(t, lines, `"notifications/progress"`), next(t, lines, `"notifications/progress"`)
	if !strings.Contains(first, `"progress":1,"progressToken":"p-1"`) || !strings.Contains(second, `"progress":2`) || strings.Contains(first, "message") {
		t.Fatal("the progress isn't the call's, rising, without words", first, second)
	}
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+pending().ID+`","approve":true}`); code != 200 {
		t.Fatal("the page couldn't decide", code)
	}
	if got := next(t, lines, `"id":2`); !strings.Contains(got, `"text":"Sent"`) {
		t.Fatal("the call's answer didn't end its events", got)
	}

	answered := make(chan string, 1)
	go func() {
		response := send(t.Context(), "POST", `{"jsonrpc":"2.0","id":3,`+call+`}}`, both)
		body, _ := io.ReadAll(response.body)
		answered <- string(body)
	}()
	c := pending()
	if response := send(t.Context(), "POST", `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId": 3}}`, both); response.code != http.StatusAccepted {
		t.Fatal("a cancel wasn't taken", response.code)
	}
	select {
	case got := <-answered:
		if !strings.Contains(got, `"held":{"id":"`+c.ID) {
			t.Fatal("a cancelled call didn't stop waiting", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a cancelled call went on waiting")
	}
	if code, _ := page(t, h, "POST", "/decision", `{"id":"`+c.ID+`","approve":false}`); code != 200 {
		t.Fatal("the page couldn't decide a cancelled call", code)
	}

	if refused := send(t.Context(), "GET", "", "application/json"); refused.code != http.StatusNotAcceptable {
		t.Fatal("a GET that takes no events was answered", refused.code)
	}
	stream := send(t.Context(), "GET", "", "text/event-stream")
	heard := events(stream.body)
	next(t, heard, ": still here")
	if err := f.s.Connectors.SetRule(f.entry.ID, f.entry.Revision, "send", gateway.RuleOff); err != nil {
		t.Fatal(err)
	}
	next(t, heard, `"method":"notifications/tools/list_changed"`)
	if list := send(t.Context(), "POST", `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, both); list.code != 200 {
		t.Fatal(list.code)
	} else if body, _ := io.ReadAll(list.body); strings.Contains(string(body), heldTool) {
		t.Fatal("a tool the owner turned off is still listed", string(body))
	}
	o.release("turn-1")
	for line := range heard {
		if strings.Contains(line, "list_changed") {
			t.Fatal("the list changed again", line)
		}
	}
}

// A turn holds as many streams and requests under way as it may.
func TestATurnsStreamsAndCallsAreBounded(t *testing.T) {
	s := &Server{}
	o := &ownerTools{s: s}
	s.owner = o
	_, capability := o.watch(t.Context(), "turn-1", "", nil)
	defer o.release("turn-1")
	o.mu.Lock()
	access := o.opens["turn-1"]
	o.mu.Unlock()
	if access == nil {
		t.Fatal("no turn")
	}
	dones := []func(){}
	for range 2 { // the same id twice holds one place
		done, room := o.underWay(access, []byte(" 1"), func() {})
		if !room {
			t.Fatal("no room for a request")
		}
		dones = append(dones, done)
	}
	for i := range mostCalls - 1 {
		done, room := o.underWay(access, []byte(strings.Repeat("9", i+2)), func() {})
		if !room {
			t.Fatal("no room for request", i)
		}
		dones = append(dones, done)
	}
	r := httptest.NewRequestWithContext(t.Context(), "POST", "/mcp?turn=turn-1", strings.NewReader(`{"jsonrpc":"2.0","id":"x","method":"ping"}`))
	r.Header.Set("Authorization", "Bearer "+capability)
	w := httptest.NewRecorder()
	o.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "as many requests under way") {
		t.Fatal("a turn had more requests under way than it may", w.Body.String())
	}
	for _, done := range dones {
		done()
	}
	o.mu.Lock()
	access.streams = mostStreams
	o.mu.Unlock()
	r = httptest.NewRequestWithContext(t.Context(), "GET", "/mcp?turn=turn-1", nil)
	r.Header.Set("Authorization", "Bearer "+capability)
	r.Header.Set("Accept", "text/event-stream")
	w = httptest.NewRecorder()
	o.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests {
		t.Fatal("a turn opened more streams than it may", w.Code)
	}
	for token, ok := range map[string]bool{`{"_meta":{"progressToken":"a"}}`: true, `{"_meta":{"progressToken":7}}`: true,
		`{"_meta":{"progressToken":null}}`: false, `{"_meta":{"progressToken":{}}}`: false, `{}`: false, `[`: false} {
		if (progressToken([]byte(token)) != nil) != ok {
			t.Fatal("a progress token was misread", token)
		}
	}
}
