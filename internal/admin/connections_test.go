package admin

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
)

// question is what the connection's tool asks, as the launcher gives it.
const question = `{"method":"elicitation/create","params":{"message":"Send it?","requestedSchema":{"type":"object","properties":{"sure":{"type":"boolean"}},"required":["sure"]}}}`

// asking is a launcher whose connection's tool asks a question when its caller can answer, and answers with the
// answer's action, or decline.
func asking(t *testing.T) *fakeLauncher {
	return &fakeLauncher{answers: map[string]func(string) (int, string){
		"POST /api/connector-tools": func(body string) (int, string) {
			var b struct {
				Name           string
				Ask            bool
				RequestState   string
				InputResponses map[string]struct{ Action string }
			}
			if json.Unmarshal([]byte(body), &b) != nil || b.Name != "gw___records__confirm" {
				t.Error("the call", body)
			}
			switch {
			case b.Ask:
				return 200, `{"resultType":"input_required","inputRequests":{"elicitation":` + question + `},"requestState":"STATESTATESTATESTATE"}`
			case b.RequestState == "STATESTATESTATESTATE":
				return 200, `{"content":[{"type":"text","text":"` + b.InputResponses["elicitation"].Action + `"}]}`
			}
			return 200, `{"content":[{"type":"text","text":"decline"}]}`
		},
	}}
}

// talk runs a session whose client answers as it goes: send writes a line to the server, next reads its next.
func talk(t *testing.T, f http.Handler) (send func(string), next func() map[string]any) {
	t.Helper()
	front := httptest.NewServer(f)
	t.Cleanup(front.Close)
	server := &Server{Platform: "darwin-arm64", Find: func(context.Context) (string, bool) { return front.URL, true },
		Owner: owner.NewClient(ownersToken)}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(t.Context(), inR, outW)
		_ = outW.Close()
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		go func() { _, _ = io.Copy(io.Discard, outR) }()
		<-done
	})
	lines := bufio.NewScanner(outR)
	send = func(line string) {
		if _, err := io.WriteString(inW, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	next = func() map[string]any {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("the server said nothing more")
		}
		var m map[string]any
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	return send, next
}

func TestAConnectionsQuestionGoesToAClientThatTakesIt(t *testing.T) {
	send, next := talk(t, asking(t))
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{"elicitation":{"form":{}}}}}`)
	if hello := obj(t, next()["result"]); obj(t, hello["capabilities"])["prompts"] == nil {
		t.Fatal("no prompts", hello)
	}
	send(call(2, "gw___records__confirm", `{}`))
	asked := next()
	if asked["method"] != "elicitation/create" || asked["id"] != "skalet-1" || obj(t, asked["params"])["message"] != "Send it?" {
		t.Fatal("the question", asked)
	}
	send(`{"jsonrpc":"2.0","id":"skalet-1","result":{"action":"accept","content":{"sure":true}}}`)
	if text, isError := text(t, next()); isError || text != "accept" {
		t.Fatal("the answer", text)
	}
	send(call(3, "gw___records__confirm", `{}`))
	asked = next()
	send(`{"jsonrpc":"2.0","id":"` + str(t, asked["id"]) + `","result":{"action":"accept","content":{"sure":"yes"}}}`)
	if text, _ := text(t, next()); text != "cancel" {
		t.Fatal("an answer the form doesn't take went", text)
	}
}

func TestAConnectionsQuestionIsDeclinedForAClientThatDoesntTakeIt(t *testing.T) {
	f := asking(t)
	a := session(t, f, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{"elicitation":{"url":{}}}}}`,
		call(2, "gw___records__confirm", `{}`))
	if text, _ := text(t, a["2"]); text != "decline" || strings.Contains(f.requests()[0].body, `"ask"`) {
		t.Fatal("a client without form elicitation was asked", text, f.requests())
	}
}

func TestConnectionsResourcesAndPromptsReachAnAgentUnchanged(t *testing.T) {
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/apps": fixed(http.StatusOK, `{"apps":[]}`),
		"GET /api/connector-resources": fixed(http.StatusOK, `{"connections":[{"id":"records","revision":"r",`+
			`"resources":[{"name":"Today","uri":"file:///today.txt","mimeType":"text/plain","description":"Today's","_meta":{"own":1}}],`+
			`"resourceTemplates":[{"name":"Record","uriTemplate":"records://{id}"}]}]}`),
		"POST /api/connector-resources": func(body string) (int, string) {
			if strings.Contains(body, "missing") {
				return http.StatusBadGateway, `{"error":"The connection's server answered with an error: Resource not found","providerError":{"code":-32602,"message":"Resource not found","data":{"uri":"records://missing"}}}`
			}
			if body != `{"connection":"records","uri":"file:///today.txt"}` {
				t.Error("the read", body)
			}
			return http.StatusOK, `{"contents":[{"uri":"file:///today.txt","text":"hello"}]}`
		},
		"GET /api/connector-prompts": fixed(http.StatusOK, `{"prompts":[{"name":"gw___records__summarize","description":"Summarize."}]}`),
		"POST /api/connector-prompts": func(body string) (int, string) {
			if body != `{"arguments":{"topic":"rain"},"name":"gw___records__summarize"}` {
				t.Error("the prompt", body)
			}
			return http.StatusOK, `{"messages":[{"role":"user","content":{"type":"text","text":"Summarize rain"}}]}`
		},
	}}
	a := session(t, f,
		`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/templates/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"skalet://connections/records/file:///today.txt"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"skalet://connections/records/records://missing"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"prompts/list"}`,
		`{"jsonrpc":"2.0","id":6,"method":"prompts/get","params":{"name":"gw___records__summarize","arguments":{"topic":"rain"}}}`,
	)
	var found map[string]any
	for _, r := range list(t, obj(t, a["1"]["result"])["resources"]) {
		if obj(t, r)["name"] == "Today" {
			found = obj(t, r)
		}
	}
	meta := obj(t, found["_meta"])
	if found["uri"] != "skalet://connections/records/file:///today.txt" || found["mimeType"] != "text/plain" || found["description"] != "Today's" ||
		meta["app.skalet/uri"] != "file:///today.txt" || meta["app.skalet/connection"] != "records" || meta["own"] != float64(1) {
		t.Fatal("the resource", found)
	}
	if template := obj(t, list(t, obj(t, a["2"]["result"])["resourceTemplates"])[0]); template["uriTemplate"] != "skalet://connections/records/records://{id}" {
		t.Fatal("the template", template)
	}
	if contents := list(t, obj(t, a["3"]["result"])["contents"]); obj(t, contents[0])["text"] != "hello" {
		t.Fatal("the read", a["3"])
	}
	if failure := obj(t, a["4"]["error"]); failure["code"] != float64(-32602) || obj(t, failure["data"])["uri"] != "records://missing" {
		t.Fatal("the server's error", a["4"])
	}
	if prompt := obj(t, list(t, obj(t, a["5"]["result"])["prompts"])[0]); prompt["name"] != "gw___records__summarize" {
		t.Fatal("the prompts", a["5"])
	}
	if messages := list(t, obj(t, a["6"]["result"])["messages"]); len(messages) != 1 {
		t.Fatal("the prompt", a["6"])
	}
}
