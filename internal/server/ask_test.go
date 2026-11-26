package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAskingSkaletInTheSidebar(t *testing.T) {
	r := start(t)
	installApp(t, r, examples(t, "static-hello"))
	ask := func(text string) Answer {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"text": text})
		status, reply := send(t, "POST", r.url("/api/ask"), string(body), nil)
		var answer Answer
		if status.StatusCode != 200 || json.Unmarshal([]byte(reply), &answer) != nil {
			t.Fatal(status.StatusCode, reply)
		}
		return answer
	}
	if a := ask("open static"); a.Open == nil || !strings.HasPrefix(*a.Open, "http://127.0.0.1:") || a.Reply != "Opening Static hello." {
		t.Fatalf("%+v", a)
	}
	if a := ask("Static Hello"); a.Open == nil {
		t.Fatalf("an app's name alone didn't open it: %+v", a)
	}
	if a := ask("stop the weather app"); a.Open != nil || !strings.Contains(a.Reply, "No app here is called “weather app”") {
		t.Fatalf("%+v", a)
	}
	if a := ask("let guests in."); !strings.Contains(a.Reply, "Guests on this network can now open") || !r.server.Settings.Get().LAN {
		t.Fatalf("%+v", a)
	}
	if a := ask("guests off"); !strings.HasPrefix(a.Reply, "Guests are kept out") || r.server.Settings.Get().LAN {
		t.Fatalf("%+v", a)
	}
	if status, _ := send(t, "POST", r.url("/api/ask"), `{"text":"   "}`, nil); status.StatusCode != 400 {
		t.Fatal("an empty request:", status.StatusCode)
	}
	// The requests and the answers are Skalet's own thread.
	_, body := send(t, "GET", r.url("/api/sessions"), "", nil)
	if !strings.Contains(body, `"kind":"you","text":"open static"`) || !strings.Contains(body, `"kind":"reply","text":"Opening Static hello."`) {
		t.Fatal(body)
	}
}
