package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
)

func TestDoorReviewFragmentRequiresOwnerAndBindsDecision(t *testing.T) {
	dir := t.TempDir()
	g, err := appdoor.Open(filepath.Join(dir, "door.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	gate, err := owner.NewGate(owner.HashOf("test-owner"))
	if err != nil {
		t.Fatal(err)
	}
	browsers, err := owner.BrowserStore(filepath.Join(dir, "browsers.json"), gate)
	if err != nil {
		t.Fatal(err)
	}
	l := launcher.New(launcher.Options{Owner: gate, Browsers: browsers, Port: func() int { return 4100 }})
	s := Server{Door: g, Launcher: l}
	s.doorRoutes()
	ticket, err := browsers.Ticket("launcher")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := browsers.Redeem(ticket)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:4100"
		r.Header.Set(owner.BrowserHeader, token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1:4100")
		w := httptest.NewRecorder()
		l.ServeHTTP(w, r)
		return w
	}
	if w := call("GET", "/api/launcher/door", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
	done := make(chan error, 1)
	raw := []byte("\n<b>review</b>")
	go func() {
		out, err := g.Pass(t.Context(), appdoor.Route{App: "notes", Direction: appdoor.Out, Peer: "connector", Operation: "send", Exchange: "1"}, raw)
		if err == nil && !bytes.Equal(raw, out) {
			t.Error("released different bytes")
		}
		done <- err
	}()
	for {
		rows, change := g.List("", "")
		if len(rows) == 0 {
			select {
			case <-change:
				continue
			case <-t.Context().Done():
				t.Fatal("no packet")
			}
		}
		entry := rows[0]
		path := "/api/launcher/door?entry=" + entry.ID
		w := call("GET", path, "", grant)
		if w.Code != 200 || w.Header().Get("X-Skalet-Pending") != "1" || !strings.Contains(w.Body.String(), "&lt;b&gt;review") || !strings.Contains(w.Body.String(), entry.Digest) {
			t.Fatal(w.Code, w.Body.String())
		}
		if w = call("GET", path+"&direction=in", "", grant); strings.Contains(w.Body.String(), entry.Digest) {
			t.Fatal("filtered packet disclosed")
		}
		if w = call("GET", path+"&seen="+entry.ID+"."+entry.Digest, "", grant); strings.Contains(w.Body.String(), "&lt;b&gt;review") {
			t.Fatal("duplicate preview on poll")
		}
		decision := "/api/door/" + entry.ID + "/decision"
		if w = call("POST", decision, `{"digest":"`+strings.Repeat("0", 64)+`","allow":true}`, grant); w.Code != 409 {
			t.Fatal(w.Code)
		}
		if w = call("POST", decision, `{"digest":"`+entry.Digest+`","allow":true}`, grant); w.Code != 204 {
			t.Fatal(w.Code, w.Body.String())
		}
		if err = <-done; err != nil {
			t.Fatal(err)
		}
		if w = call("GET", path, "", grant); strings.Contains(w.Body.String(), "data-decision") {
			t.Fatal("completed packet offered for decision")
		}
		break
	}
}
func TestWorkspaceActionsCompareRevisions(t *testing.T) {
	s := &Server{Data: paths.Data(t.TempDir())}
	call := func(action string, rev int) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), "POST", "/api/workspace/actions", strings.NewReader(action))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", strconv.Quote(strconv.Itoa(rev)))
		w := httptest.NewRecorder()
		s.workspace(w, r)
		return w
	}
	boot := `{"scope":"workspace","do":"boot","legacy":{"layout":{},"pages":[],"visible":true}}`
	w := call(boot, 0)
	var result workspaceState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Revision != 1 || !bytes.Contains(result.Layout, []byte(`"visible":true`)) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = call(boot, 1); !strings.Contains(w.Body.String(), `"revision":1`) {
		t.Fatal("idempotent boot", w.Body.String())
	}
	ch := make(chan int, 2)
	for _, at := range []string{"bottom", "top"} {
		go func() { ch <- call(`{"scope":"setup","do":"rename","setup":"w1","name":"`+at+`"}`, 1).Code }()
	}
	x, y := <-ch, <-ch
	if min(x, y) != 200 || max(x, y) != 409 {
		t.Fatal(x, y)
	}
	if w = call(`{"scope":"page","do":"open","url":"https://outside.example"}`, 2); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if w = call(boot, 2); !strings.Contains(w.Body.String(), `"revision":2`) {
		t.Fatal("rejected edit changed state")
	}
}

func TestMalformedWorkspaceActionLeavesRevisionAlone(t *testing.T) {
	s := Server{Data: paths.Data(t.TempDir())}
	for _, bad := range []string{
		`{"scope":"tile","do":"resize","split":"s1"}`,
		`{"scope":"page","do":"resize","split":"s1","ratio":0.75}`,
		`{"scope":"setup","do":"move","setup":"w2"}`,
		`{"scope":"tile","do":"focus","pane":"s1"}`,
	} {
		r := httptest.NewRequestWithContext(t.Context(), "POST", "/api/workspace/actions", strings.NewReader(bad))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", `"0"`)
		w := httptest.NewRecorder()
		s.workspace(w, r)
		if w.Code != 400 {
			t.Fatalf("accepted malformed edit %s: %d", bad, w.Code)
		}
	}
}
