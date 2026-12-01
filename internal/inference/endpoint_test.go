//go:build !first

package inference

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// formats is what a fake endpoint speaks.
type formats struct{ messages, responses, chat bool }

// fakeEndpoint is a stand-in for an inference server on loopback, as OpenAI- and Anthropic-format servers answer: its
// models at /v1/models (context as vLLM, a gateway and llama-server give it), and a request no model can run refused as
// invalid where it speaks the format, not found where it doesn't. With key, it answers nothing without that key, as a
// bearer token or Anthropic's x-api-key. It runs no model.
func fakeEndpoint(t *testing.T, speaks formats, key string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"qwen3-coder:30b","max_model_len":65536},` +
			`{"id":"claude-sonnet-4-5","context_length":200000},{"id":"models/coder.gguf","meta":{"n_ctx_train":131072}}]}`))
	})
	format := func(path string, has bool) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("content-type", "application/json")
			if has {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"model is required"}}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"Not Found"}`))
		})
	}
	format("/v1/messages", speaks.messages)
	format("/v1/responses", speaks.responses)
	format("/v1/chat/completions", speaks.chat)
	var handler http.Handler = mux
	if key != "" {
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("authorization") != "Bearer "+key || r.Header.Get("x-api-key") != key {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"type":"authentication_error","message":"invalid key"}}`))
				return
			}
			mux.ServeHTTP(w, r)
		})
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

var allModels = []Model{{"qwen3-coder:30b", 65536}, {"claude-sonnet-4-5", 200000}, {"models/coder.gguf", 131072}}

// A check finds which formats an endpoint speaks by how it answers, and its models with their context.
func TestACheckFindsWhatAnEndpointSpeaks(t *testing.T) {
	cases := []formats{
		{true, true, true},   // as Ollama, llama-server, LM Studio, vLLM, LocalAI
		{true, false, false}, // as a company's gateway in front of Claude
		{false, true, true},  // as one with no Anthropic format
		{false, false, true}, // Chat Completions only: neither runtime's
	}
	for _, c := range cases {
		server := fakeEndpoint(t, c, "")
		found := NewChecker().Check(t.Context(), server.URL, "")
		want := Formats{AnthropicMessages: c.messages, OpenAIResponses: c.responses, ChatCompletions: c.chat}
		if found.Formats != want || !slices.Equal(found.Models, allModels) || found.Problem != "" {
			t.Fatalf("%+v: %+v", c, found)
		}
	}
	if found := NewChecker().Check(t.Context(), "http://127.0.0.1:1", ""); found.Problem == "" ||
		found.Formats != (Formats{}) {
		t.Fatalf("nothing there: %+v", found)
	}
}

// A key goes with every request; one refused says so, and what the endpoint speaks stays unknown.
func TestAKeyIsSentAndARefusedOneSaysSo(t *testing.T) {
	server := fakeEndpoint(t, formats{true, true, false}, "sk-test-key")
	refused := NewChecker().Check(t.Context(), server.URL, "")
	if refused.Formats != (Formats{}) || !strings.Contains(refused.Problem, "refused the key") {
		t.Fatalf("%+v", refused)
	}
	if found := NewChecker().Check(t.Context(), server.URL, "sk-test-key"); !found.Formats.AnthropicMessages ||
		!found.Formats.OpenAIResponses || found.Problem != "" {
		t.Fatalf("%+v", found)
	}
}

// A redirect is never followed: it could take the key to another address.
func TestNoRedirectIsFollowed(t *testing.T) {
	var reached atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer elsewhere.Close()
	moving := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// #nosec G710 -- the test's own redirect, to its own other server, which must never be reached
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer moving.Close()
	found := NewChecker().Check(t.Context(), moving.URL, "sk-test-key")
	if reached.Load() != 0 || found.Formats != (Formats{}) || found.Problem == "" {
		t.Fatalf("%d %+v", reached.Load(), found)
	}
}

// What a format's probe answer means: checked and refused, or no such route; a refused key says nothing of the route.
func TestSpeaksByHowItAnswers(t *testing.T) {
	cases := []struct {
		status int
		body   string
		speaks bool
	}{
		{400, `{"error":{"message":"model is required"}}`, true},
		{422, `{"detail":[{"loc":["body","model"]}]}`, true},
		{401, `{"error":{"type":"authentication_error"}}`, false},
		{403, ``, false},
		{404, `404 page not found`, false},
		{404, `{"detail":"Not Found"}`, false},
		{404, `{"error":{"type":"not_found_error","message":"model '' not found"}}`, true},
		{404, `{"error":"not found"}`, false},
		{405, `Method Not Allowed`, false},
		{500, `{"error":{"message":"boom"}}`, false},
		{0, ``, false},
	}
	for _, c := range cases {
		if got := speaks(c.status, []byte(c.body)); got != c.speaks {
			t.Errorf("%d %s: %v", c.status, c.body, got)
		}
	}
}

// An address is http or https with its host, maybe a path; plain http only to this computer or a private network.
func TestEndpointAddresses(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"http://127.0.0.1:11434", "http://127.0.0.1:11434"},
		{"http://127.0.0.1:11434/", "http://127.0.0.1:11434"},
		{"http://127.0.0.1:11434/v1", "http://127.0.0.1:11434"},
		{"http://127.0.0.1:11434/v1/", "http://127.0.0.1:11434"},
		{"https://gateway.example.com/anthropic", "https://gateway.example.com/anthropic"},
		{"\thttps://router.example/api/v1\n", "https://router.example/api"},
		{"http://[fe80::1]:8000", "http://[fe80::1]:8000"},
		{"https://gateway.example.com/team/claude/v1", "https://gateway.example.com/team/claude"},
	} {
		if got, err := endpointURL(c.raw); err != nil || got != c.want {
			t.Errorf("%q: %q %v", c.raw, got, err)
		}
	}
	for _, bad := range []string{"ftp://x", "http://user:pw@x", "http://x?a=1", "http://x#f", "x:11434", "http://", "http://x/../y"} {
		if _, err := endpointURL(bad); status(err) != 400 {
			t.Errorf("%q: %v", bad, err)
		}
	}
	ctx := context.Background()
	if err := checkScheme(ctx, "http://8.8.8.8:11434"); err == nil || status(err) != 400 || !strings.Contains(err.Error(), "https only") {
		t.Fatal(err)
	}
	for _, ok := range []string{"http://127.0.0.1:11434", "http://192.168.1.20:8000", "http://100.101.102.103:11434",
		"https://8.8.8.8"} {
		if err := checkScheme(ctx, ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, ip := range []string{"127.0.0.1", "::1", "10.0.0.5", "172.16.3.4", "192.168.1.20", "169.254.1.1", "fd00::1",
		"fe80::1", "100.101.102.103"} {
		if !privateIP(mustAddr(t, ip)) {
			t.Errorf("%s isn't private", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2001:4860:4860::8888", "100.128.0.1", "::ffff:8.8.8.8"} {
		if privateIP(mustAddr(t, ip)) {
			t.Errorf("%s is private", ip)
		}
	}
}
