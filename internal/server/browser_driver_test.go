package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// driver is a WebDriver session in Chrome on the test runner, at the workspace. All page scripts execute in the browser.
type driver struct {
	call func(method, path string, body any) json.RawMessage
	send func(method, path string, body any) (json.RawMessage, *driverError)
	at   string
	t    *testing.T
}

// driverError is what WebDriver answered a command it couldn't carry out.
type driverError struct {
	Status  int
	Error   string `json:"error"`
	Message string `json:"message"`
}

// unloaded says whether the document a script ran in went away under it, after took: a frame that takes its ticket on
// /.skalet/open and goes on to the app's page, or a view's content that renders as a new document. ChromeDriver tells
// it as a script error, or as a script timeout long before a script's time (30 s) is up.
func (e *driverError) unloaded(took time.Duration) bool {
	return (e.Error == "javascript error" && strings.Contains(e.Message, "document unloaded")) || (e.Error == "script timeout" && took < 10*time.Second)
}

// openWorkspace starts a session and opens the workspace with the launcher's ticket. It ends with the test.
func openWorkspace(t *testing.T, ctx context.Context, address, ticket string) *driver {
	t.Helper()
	endpoint := os.Getenv("WEBDRIVER_URL")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:9515"
	}
	base, err := url.Parse(endpoint)
	if err != nil || base.Scheme != "http" || base.Hostname() != "127.0.0.1" {
		t.Fatal("WEBDRIVER_URL must be a loopback HTTP endpoint")
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(method, path string, body any) (json.RawMessage, *driverError) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(endpoint, "/")+path, bytes.NewReader(b)) // #nosec G704 -- validated loopback WebDriver endpoint with redirects disabled.
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		res, err := client.Do(r) // #nosec G704 -- validated loopback WebDriver endpoint with redirects disabled.
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if err != nil {
			t.Fatal(err)
		}
		var packet struct{ Value json.RawMessage }
		if json.Unmarshal(data, &packet) != nil {
			t.Fatalf("WebDriver %s %s: HTTP %d, not JSON", method, path, res.StatusCode)
		}
		if res.StatusCode != 200 {
			failed := &driverError{Status: res.StatusCode}
			_ = json.Unmarshal(packet.Value, failed)
			return nil, failed
		}
		return packet.Value, nil
	}
	call := func(method, path string, body any) json.RawMessage {
		t.Helper()
		value, failed := send(method, path, body)
		if failed != nil {
			t.Fatalf("WebDriver %s %s: HTTP %d, %s: %s", method, path, failed.Status, failed.Error, failed.Message)
		}
		return value
	}
	desired := map[string]any{"browserName": "chrome", "goog:chromeOptions": map[string]any{"args": []string{"--headless", "--window-size=1120,760"}}}
	var session struct{ SessionID string }
	if json.Unmarshal(call("POST", "/session", map[string]any{"capabilities": map[string]any{"alwaysMatch": desired}}), &session) != nil || session.SessionID == "" {
		t.Fatal("missing WebDriver session")
	}
	at := "/session/" + url.PathEscape(session.SessionID)
	// The session ends after the test's Skalet, whose context is gone by then: on a context of its own, and at best, as
	// the driver goes with the run.
	t.Cleanup(func() {
		r, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodDelete, strings.TrimRight(endpoint, "/")+at, nil) // #nosec G704 -- validated loopback WebDriver endpoint with redirects disabled.
		if err != nil {
			return
		}
		if res, err := client.Do(r); err == nil { // #nosec G704 -- validated loopback WebDriver endpoint with redirects disabled.
			_ = res.Body.Close()
		}
	})
	call("POST", at+"/url", map[string]string{"url": address + "/#ticket=" + url.QueryEscape(ticket)})
	return &driver{call: call, send: send, at: at, t: t}
}

// script runs body in the current frame, with wait, get and click, and fails the test with what it threw.
func (d *driver) script(body string) {
	d.t.Helper()
	src := `const done=arguments[arguments.length-1],wait=async f=>{const until=performance.now()+6000;while(performance.now()<until){const result=f();if(result)return result;await new Promise(r=>setTimeout(r,20))}throw Error("element did not appear")},get=s=>wait(()=>document.querySelector(s)),click=async s=>(await get(s)).click();(async()=>{` + body + `})().then(()=>done("ok"),e=>done(String(e)))`
	// A document that goes away under the script runs it again in the next one, as long as a wait would take: a script
	// that changes what it waits on, such as a click, ends before what it set off can replace its document.
	for until := time.Now().Add(6 * time.Second); ; {
		sent := time.Now()
		got, failed := d.send("POST", d.at+"/execute/async", map[string]any{"script": src, "args": []any{}})
		switch {
		case failed != nil && failed.unloaded(time.Since(sent)) && time.Now().Before(until):
			continue
		case failed != nil:
			d.t.Fatalf("WebDriver script: HTTP %d, %s: %s", failed.Status, failed.Error, failed.Message)
		case string(got) != `"ok"`:
			d.t.Fatalf("browser assertion: %s", got)
		}
		return
	}
}

// frame enters the frame sel finds in the current one; top goes back to the page.
func (d *driver) frame(sel string) {
	d.t.Helper()
	ref := d.call("POST", d.at+"/element", map[string]string{"using": "css selector", "value": sel})
	d.call("POST", d.at+"/frame", map[string]any{"id": ref})
}
func (d *driver) top() { d.call("POST", d.at+"/frame", map[string]any{"id": nil}) }

func exerciseWorkspace(t *testing.T, ctx context.Context, address, ticket string) {
	t.Helper()
	d := openWorkspace(t, ctx, address, ticket)
	call, at, script, frame := d.call, d.at, d.script, d.frame
	script(`await get('#apps .tile-open');if(location.hash)throw Error('ticket remained');
const m=await(await fetch((await get('link[rel=manifest]')).href)).json();if(m.display!=='standalone')throw Error('invalid manifest');
await click('#settings-button');await wait(()=>document.querySelector('#settings')?.textContent.includes('Workspace address'));
await wait(()=>Array.from(document.links).find(a=>a.textContent===location.origin+'/'));
(await wait(()=>Array.from(document.querySelectorAll('#settings button')).find(b=>b.textContent.trim()==='Close'||b.getAttribute('aria-label')==='Close'))).click();
(await wait(()=>Array.from(document.querySelectorAll('button')).find(b=>b.textContent.trim()==='Sample analysis'))).click();`)
	call("POST", at+"/timeouts", map[string]int{"implicit": 6000})
	frame(`iframe[title="Orders"]`)
	frame(`iframe[title="View content"]`)
	// The view's content is a new document when it first shows and again when it renders.
	script(`await click('[data-action=total]')`)
	script(`await wait(()=>document.body.innerText.includes('Order total 42'))`)
	call("POST", at+"/frame", map[string]any{"id": nil})
	script(`(await wait(()=>Array.from(document.querySelectorAll('#view-window button')).find(b=>b.textContent.trim()==='Close'||b.getAttribute('aria-label')==='Close'))).click();
await click('#apps .tile-open');await get('iframe.workspace-frame');`)
	frame("iframe.workspace-frame")
	script(`await wait(()=>document.body.innerText.includes('Hello from a static app'))`)
	call("POST", at+"/frame", map[string]any{"id": nil})
	call("POST", at+"/refresh", map[string]any{})
	script(fmt.Sprintf(`await wait(()=>location.origin=== %q && !location.hash);await get('#app-menu')`, address))
}
