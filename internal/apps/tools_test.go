package apps

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// call is a tool call to a stand-in for an app's service.
func call(t *testing.T, handler http.HandlerFunc, input string) (string, error) {
	t.Helper()
	service := httptest.NewServer(handler)
	t.Cleanup(service.Close)
	answer, err := postTool(context.Background(), toolCall{address: strings.TrimPrefix(service.URL, "http://"),
		token: "the-run-token", listener: "main", path: "/.tools", app: "Notes", tool: "add_note", origin: OwnerAgent},
		[]byte(input))
	return string(answer), err
}

// A call reaches the app's service at its tools path, with the run's proxy token, the owner's audience, the listener
// and who calls, all Skalet's to say; the app's JSON comes back as it was.
func TestAToolsCallCarriesItsCallerAndBringsBackTheAppsJSON(t *testing.T) {
	var method, path, body string
	header := http.Header{}
	answer, err := call(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, header = r.Method, r.URL.Path, r.Header.Clone()
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"added":1}`))
	}, `{"text":"milk"}`)
	if err != nil || answer != `{"added":1}` {
		t.Fatalf("%q %v", answer, err)
	}
	if method != http.MethodPost || path != "/.tools/add_note" || body != `{"text":"milk"}` {
		t.Fatalf("%s %s %s", method, path, body)
	}
	for name, want := range map[string]string{"x-skalet-proxy": "the-run-token", "x-skalet-audience": "owner",
		"x-skalet-listener": "main", "x-skalet-origin": "owner-agent", "content-type": "application/json"} {
		if header.Get(name) != want {
			t.Errorf("%s: %q", name, header.Get(name))
		}
	}
}

// What a tool that refused, answered no JSON, answered too much, redirected or didn't answer at all becomes: Skalet's
// words, with the tool's own reason on one line within its limit, where it gave one.
func TestAToolThatFailsIsSaidSoInSkaletsWords(t *testing.T) {
	cases := map[string]struct {
		handler http.HandlerFunc
		want    string
	}{
		"a refusal with its reason": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"no such\nnote,   really"}`))
		}, "Notes's tool add_note refused it (422). It says: no such note, really"},
		"a refusal with no reason": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("<html>stack trace</html>"))
		}, "Notes's tool add_note refused it (500)."},
		"a reason over its limit": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"` + strings.Repeat("é", toolReasonChars+50) + `"}`))
		}, "It says: " + strings.Repeat("é", toolReasonChars)},
		"an answer that isn't JSON": {func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("added"))
		}, "didn't answer JSON"},
		"an answer over its limit": {func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`"` + strings.Repeat("x", toolAnswerMax) + `"`))
		}, "answered more than 4 MB"},
		"a redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.com/elsewhere", http.StatusFound)
		}, "refused it (302)"},
	}
	for name, c := range cases {
		answer, err := call(t, c.handler, `{}`)
		if err == nil || !strings.Contains(err.Error(), c.want) || answer != "" {
			t.Errorf("%s: %q %v", name, answer, err)
		}
		if name == "a reason over its limit" && strings.Contains(err.Error(), strings.Repeat("é", toolReasonChars+1)) {
			t.Errorf("the reason wasn't cut to %d characters", toolReasonChars)
		}
	}
	_, err := postTool(context.Background(), toolCall{address: "127.0.0.1:1", path: "/.tools", app: "Notes",
		tool: "add_note"}, []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Fatalf("no service: %v", err)
	}
}
