package launcherview_test

import (
	"html"
	"net/http/httptest"
	"strings"
	"testing"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/launcherview"
	"skalet.app/skalet/internal/runtimes"
)

func rendered(t *testing.T, name string, v any) string {
	t.Helper()
	w := httptest.NewRecorder()
	launcherview.Render(w, name, v)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatal(w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestRuntimeCards(t *testing.T) {
	base := runtimes.Status{ID: "codex", Name: "Codex", Sandboxed: true, Install: "https://codex.example/"}
	for _, tc := range []struct {
		name         string
		set          func(*runtimes.Status)
		want, absent string
	}{
		{"missing", func(s *runtimes.Status) { s.Problem = new("Codex isn't on this device.") }, "How to install", "data-poll"},
		{"found", func(s *runtimes.Status) { s.Program = new("/codex") }, "Use another program", "How to install"},
		// Without the sandbox, it says why it can't run here, and offers nothing to do: no install, no program, no sign-in.
		{"no sandbox", func(s *runtimes.Status) {
			s.Sandboxed = false
			s.Problem = new("Codex can't run here: the sandbox isn't verified.")
		}, "Codex can't run here: the sandbox isn't verified.", "data-command"},
		{"no sandbox, no link", func(s *runtimes.Status) {
			s.Sandboxed = false
			s.Problem = new("Codex can't run here: the sandbox isn't verified.")
		}, "the sandbox isn't verified", "How to install"},
		{"sign in", func(s *runtimes.Status) {
			s.Program = new("/codex")
			s.Version = new("1")
			s.SignedIn = new(false)
			s.Elsewhere = true
		}, "Sign in from another device", "Signed in."},
		{"waiting", func(s *runtimes.Status) {
			s.SignIn = &runtimes.SignInView{State: "waiting", TakesCode: true, URL: new("https://signin.example/")}
		}, "data-command=\"code\"", "Sign in from another device"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := base
			tc.set(&s)
			body := html.UnescapeString(rendered(t, "runtime", s))
			if !strings.Contains(body, tc.want) || strings.Contains(body, tc.absent) {
				t.Fatal(body)
			}
		})
	}
}
func TestAppAndConnectorPanelsEscapeExternalMetadata(t *testing.T) {
	problem := "Its port is taken."
	for _, v := range []apps.View{{ID: "notes", Name: "<notes>", Open: new("http://127.0.0.1:4111")},
		{ID: "notes", Name: "<notes>", Problem: &problem}} {
		body := rendered(t, "apps", []apps.View{v})
		if strings.Contains(body, "<notes>") || !strings.Contains(body, "&lt;notes&gt;") ||
			strings.Contains(body, problem) != (v.Problem != nil) || strings.Contains(body, `href=`) != (v.Open != nil) {
			t.Fatal(body)
		}
	}
	e := gateway.Entry{HasSignIn: true,
		ID:    "notes",
		URL:   "https://connector.example",
		Tools: []gateway.Tool{{Name: "search", Description: "<em>text</em>", Input: []byte(`{"type":"object"}`)}}}
	body := rendered(t, "connectors", []gateway.Entry{e})
	if strings.Contains(body, "<em>") || !strings.Contains(body, "Signed in with token") || !strings.Contains(body, "&lt;em&gt;") ||
		strings.Contains(body, "Added by") {
		t.Fatal(body)
	}
}

// An app's connection shows whose it is, the owner's own rule for each tool, with the app's where it is stricter, and
// an off the owner gave it.
func TestAnAppsConnectionShowsTheOwnersWord(t *testing.T) {
	e := gateway.Entry{ID: "work-mail", App: "notes", OwnerOff: true, Rules: map[string]string{"read": "off"}, AppRules: map[string]string{"send": "ask"},
		Tools: []gateway.Tool{{Name: "send", Input: []byte(`{"type":"object"}`)}, {Name: "read", Input: []byte(`{"type":"object"}`)}}}
	body := rendered(t, "connectors", []gateway.Entry{e})
	send, read, _ := strings.Cut(body, `data-tool="read"`)
	if !strings.Contains(body, "Added by notes") || !strings.Contains(body, "Off, by you") || !strings.Contains(send, `<option value="on" selected>`) ||
		!strings.Contains(send, "notes asks first") || !strings.Contains(read, `<option value="off" selected>`) || strings.Contains(read, "notes") {
		t.Fatal(body)
	}
}

func TestFragmentNegotiationAndRenderErrors(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), "GET", "/api/apps", nil)
	w := httptest.NewRecorder()
	if launcherview.Requested(w, r) {
		t.Fatal("regular API clients need JSON")
	}
	r.Header.Set("Accept", "text/vnd.skalet.fragment+html")
	if !launcherview.Requested(w, r) || w.Header().Get("Vary") != "Accept" {
		t.Fatal("explicit fragment negotiation")
	}
	w = httptest.NewRecorder()
	launcherview.Render(w, "apps", []string{"not an app"})
	if w.Code != 500 || strings.Contains(w.Body.String(), "<li") {
		t.Fatal("partial template response", w.Code, w.Body.String())
	}
}
