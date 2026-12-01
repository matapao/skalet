package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/version"
)

// fakeEngine answers as Skalet's engine does: it says which runtime folder and owner tools it was given, and its turn
// opens the app its prompt names through the owner tools, as a runtime's run would.
const fakeEngine = `import { createServer } from 'node:http';
const env = process.env;
const at = env.SKALET_LISTEN_MAIN.lastIndexOf(':');
const call = (turn, name, args) => fetch(env.SKALET_OWNER_TOOLS_URL + '?turn=' + turn, { method: 'POST',
  headers: { authorization: 'Bearer ' + env.SKALET_OWNER_TOOLS_TOKEN, 'content-type': 'application/json' },
  body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } }) }).then((r) => r.json());
createServer(async (request, response) => {
  if (request.url === '/health') return response.end('{"ok":true}');
  if (request.headers['x-skalet-proxy'] !== env.SKALET_PROXY_TOKEN) return response.writeHead(403).end();
  if (request.url === '/runtimes') return response.end(JSON.stringify({ runtimes: [{ id: 'claude-code', name: 'Claude Code',
    ready: true, signIn: false, detail: 'folder ' + Boolean(env.CLAUDE_CONFIG_DIR) + ', tools ' + Boolean(env.SKALET_OWNER_TOOLS_TOKEN),
    model: { currentValue: '', options: [{ value: 'fast', name: 'Fast' }] } }] }));
  if (request.method === 'POST' && request.url === '/turns') {
    let body = '';
    for await (const chunk of request) body += chunk;
    const { turn, prompt } = JSON.parse(body);
    response.writeHead(200, { 'content-type': 'text/event-stream' });
    const send = (event, data) => response.write('event: ' + event + '\ndata: ' + JSON.stringify(data) + '\n\n');
    send('text', { text: 'Opening…' });
    const opened = await call(turn, 'open_app', { app: prompt });
    send('tool', { tool: 'mcp__skalet__open_app', summary: JSON.stringify(opened.result.structuredContent) });
    send('done', { ok: true, text: 'Opened ' + prompt + '.' });
    return response.end();
  }
  response.writeHead(404).end();
}).listen(Number(env.SKALET_LISTEN_MAIN.slice(at + 1)), env.SKALET_LISTEN_MAIN.slice(0, at));
process.stdin.on('end', () => process.exit(0)).resume();
`

// The engine's events are read for as long as the turn's response wants them: when it ends with events still to
// come, nobody takes them, and the reader ends rather than wait for ever.
func TestTheEventReaderEndsWithItsTurn(t *testing.T) {
	stream := strings.NewReader(strings.Repeat("event: text\ndata: {\"text\":\"more\"}\n\n", 100))
	ctx, stop := context.WithCancel(context.Background())
	events, ended := make(chan sse), make(chan struct{})
	go func() {
		readEvents(ctx, stream, events)
		close(ended)
	}()
	if event := <-events; event.name != "text" {
		t.Fatal(event)
	}
	stop() // the turn's response has gone, with 99 events unread
	select {
	case <-ended:
	case <-time.After(10 * time.Second): // the race's own limit: it ends at once, or never
		t.Fatal("the reader outlived its turn")
	}
}

func TestTheSidebarAsksTheEngine(t *testing.T) {
	r := start(t)
	if err := engine.Install(context.Background(), r.server.Apps, r.server.Data, version.Version, []byte(fakeEngine)); err != nil {
		t.Fatal(err)
	}
	_, view := installApp(t, r, examples(t, "static-hello"))
	// The engine is Skalet's own: no app of the owner's, and not theirs to remove.
	if _, body := send(t, "GET", r.url("/api/apps"), "", nil); strings.Contains(body, engine.ID) {
		t.Fatal("the engine was listed:", body)
	}
	if status, _ := send(t, "DELETE", r.url("/api/apps/"+engine.ID), "", nil); status.StatusCode != 403 {
		t.Fatal("the engine was removed:", status.StatusCode)
	}
	// It gets the runtime's folder and the owner's tools.
	if _, body := send(t, "GET", r.url("/api/assistant/runtimes"), "", nil); !strings.Contains(body, `"detail":"folder true, tools true"`) {
		t.Fatal(body)
	}
	if status, _ := send(t, "POST", r.url("/api/assistant/turns"), `{"runtime":"gemini","prompt":"hi"}`, nil); status.StatusCode != 400 {
		t.Fatal("a runtime Skalet doesn't know:", status.StatusCode)
	}
	request, err := http.NewRequestWithContext(context.Background(), "POST", r.url("/api/assistant/turns"),
		strings.NewReader(`{"runtime":"claude-code","prompt":"static-hello","model":"fast"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("content-type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	names, opened := []string{}, ""
	scanner := bufio.NewScanner(response.Body)
	var name string
	for scanner.Scan() {
		line := scanner.Text()
		if after, ok := strings.CutPrefix(line, "event: "); ok {
			name = after
			names = append(names, name)
		}
		if after, ok := strings.CutPrefix(line, "data: "); ok && name == "open" {
			var open struct{ URL string }
			_ = json.Unmarshal([]byte(after), &open)
			opened = open.URL
		}
	}
	if len(names) < 5 || names[0] != "turn" || names[len(names)-1] != "done" || !slices.Contains(names, "text") ||
		!slices.Contains(names, "tool") || view.Open == nil || opened != *view.Open {
		t.Fatalf("events %v, opened %q", names, opened)
	}
	// The request and its reply are Skalet's own thread.
	_, body := send(t, "GET", r.url("/api/sessions"), "", nil)
	if !strings.Contains(body, `"kind":"you","text":"static-hello"`) || !strings.Contains(body, `"kind":"reply","text":"Opened static-hello."`) {
		t.Fatal(body)
	}
	// The owner's tools are the engine's alone.
	tools := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if status, _ := send(t, "POST", r.url(OwnerPath), tools, nil); status.StatusCode != 401 {
		t.Fatal("the owner's tools answered without their token:", status.StatusCode)
	}
	// Node's fetch says Sec-Fetch-Mode, as a page's would; the token, not the origin check, guards these.
	if status, body := send(t, "POST", r.url(OwnerPath), tools, map[string]string{"authorization": "Bearer " + r.server.owner.token,
		"sec-fetch-mode": "cors"}); status.StatusCode != 200 ||
		!strings.Contains(body, `"name":"open_app"`) || !strings.Contains(body, `"name":"recent_activity"`) {
		t.Fatal(status.StatusCode, body)
	}
	// And no other app gets them.
	_, service := installApp(t, r, examples(t, "service-hello"))
	if service.Open == nil {
		t.Fatal("service-hello has no page")
	}
	if _, body := send(t, "GET", *service.Open+"/env", "", nil); strings.Contains(body, "SKALET_OWNER_TOOLS") {
		t.Fatal("an app got the owner's tools:", body)
	}
}
