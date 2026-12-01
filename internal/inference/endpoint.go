//go:build !first

// Package inference keeps the inference endpoints the owner adds, an OpenAI- or Anthropic-format server anywhere it
// runs, on this computer, the network or a company's gateway, and which of their models each app's runtimes may use.
// Skalet installs nothing and looks for nothing by itself: the owner gives an endpoint's address (the launcher's guides
// say each common server's), and Skalet checks it then, asking only that address what it speaks. It maps each in one
// standard way: Anthropic's Messages API for Claude Code, OpenAI's Responses API for Codex; it translates neither.
package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/web"
)

// Limits of checking an endpoint, each with its reason.
const (
	// askTime bounds one request: a server on this computer or its network answers in milliseconds, a gateway on the
	// internet within a second or two, and one that doesn't answer mustn't hold the launcher.
	askTime = 5 * time.Second
	// answerMax bounds one answer's bytes: a long model list is a few hundred KB.
	answerMax = 1 << 20
	// ModelsMax is the most models kept of one endpoint: a list longer than that is none a person chooses from.
	ModelsMax = 500
	// modelChars is the longest model id kept: a path to a model's file, as llama-server names one, fits.
	modelChars = 512
	// contextMax is the largest context window kept, as schemas/inference.schema.json bounds it: past any model's
	// window, so a size beyond it (or below one token) says nothing, and is kept as unknown.
	contextMax = 100_000_000
)

// resolver gives the addresses a host name has now, as the system's resolver answers.
type resolver func(ctx context.Context, host string) ([]netip.Addr, error)

func lookupIP(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// Formats are what an endpoint speaks: Anthropic's Messages API (what Claude Code speaks), OpenAI's Responses API
// (Codex's), and OpenAI's Chat Completions, which neither runtime speaks, so an endpoint with only that serves neither.
type Formats struct {
	AnthropicMessages bool `json:"anthropicMessages"`
	OpenAIResponses   bool `json:"openaiResponses"`
	ChatCompletions   bool `json:"chatCompletions"`
}

// Model is one of an endpoint's models: its id as the endpoint names it, and its context window where it says it.
type Model struct {
	ID            string `json:"id"`
	ContextTokens int    `json:"contextTokens,omitempty"`
}

// sharedSpace is 100.64.0.0/10 (RFC 6598), never routed on the internet: where a private network such as Tailscale
// puts its devices, as a computer with a GPU that a Pi reaches is.
var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

// privateIP is an address on this computer, or on a private, link-local or shared network.
func privateIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || sharedSpace.Contains(ip)
}

// errPublicHTTP is plain http to an address on the internet: a key and a prompt would cross it in the open.
var errPublicHTTP = errors.New("an endpoint on the internet is reached over https only; http is for this computer and " +
	"private networks (loopback, 10/8, 172.16/12, 192.168/16, 169.254/16, 100.64/10, fc00::/7, fe80::/10)")

// endpointURL is an endpoint's address as the owner gives it, made plain: http or https, its host and port, and the
// path it serves under, if any (the runtimes add /v1/... to it), with no query, fragment or user.
func endpointURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || strings.Contains(u.Path, "..") {
		return "", web.Fail(http.StatusBadRequest, "An endpoint's address is http:// or https://, its host and port, and "+
			"maybe the path it serves under, such as http://127.0.0.1:11434 or https://gateway.example.com/anthropic.")
	}
	// the path as it was written, escapes kept: decoded, "%20" would be a space no address holds
	path := strings.TrimSuffix(strings.TrimSuffix(u.EscapedPath(), "/"), "/v1")
	return u.Scheme + "://" + u.Host + path, nil
}

// privateAddrs are the addresses host resolves to now, when it has some and every one is on this computer or a private
// network; nil otherwise.
func privateAddrs(ctx context.Context, resolve resolver, host string) []netip.Addr {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	ips, err := resolve(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil
	}
	for _, ip := range ips {
		if !privateIP(ip) {
			return nil
		}
	}
	return ips
}

// privateHost is whether host is this computer or on a private network, every address it resolves to.
func privateHost(ctx context.Context, host string) bool {
	return privateAddrs(ctx, lookupIP, host) != nil
}

// pinned is base as a runtime is given it. An https address stays by its name, which TLS checks wherever it leads. A
// plain http one, which nothing checks, is given by the address its host resolves to now, when every address it has is
// on this computer or a private network (the first of them, as a check connects to): so the key and the prompts go
// where Skalet allowed, whatever the name server answers later. false when they can't: an address on the internet, or
// none.
func pinned(ctx context.Context, resolve resolver, base string) (string, bool) {
	u, err := url.Parse(base)
	if err != nil {
		return "", false
	}
	if u.Scheme != "http" {
		return base, true
	}
	ips := privateAddrs(ctx, resolve, u.Hostname())
	if ips == nil {
		return "", false
	}
	ip := ips[0].Unmap().String() // an IPv6 zone is kept: url writes its % as %25
	switch {
	case u.Port() != "":
		u.Host = net.JoinHostPort(ip, u.Port())
	case strings.Contains(ip, ":"):
		u.Host = "[" + ip + "]"
	default:
		u.Host = ip
	}
	return u.String(), true
}

// checkScheme says why base can't be an endpoint's address, or nil: http only to this computer or a private network.
func checkScheme(ctx context.Context, base string) error {
	u, err := url.Parse(base)
	if err != nil {
		return web.Fail(http.StatusBadRequest, "That isn't an endpoint's address.")
	}
	if u.Scheme == "http" && !privateHost(ctx, u.Hostname()) {
		return web.Fail(http.StatusBadRequest, errPublicHTTP.Error()+".")
	}
	return nil
}

// Checker asks an endpoint what it is, when the owner adds or checks it: never by itself, and only that address.
type Checker struct {
	private *http.Client // plain http, to this computer and private networks only, checked as it connects
	public  *http.Client // https, anywhere, through the computer's proxy where it has one
}

// NewChecker makes the clients: neither follows a redirect, which could take a key elsewhere.
func NewChecker() *Checker {
	dialer := &net.Dialer{Timeout: askTime}
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	privateDial := func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := lookupIP(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if !privateIP(ip) {
				return nil, errPublicHTTP
			}
		}
		if len(ips) == 0 {
			return nil, errPublicHTTP
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].Unmap().String(), port))
	}
	return &Checker{
		private: &http.Client{Timeout: askTime, CheckRedirect: noRedirect,
			Transport: &http.Transport{Proxy: nil, DialContext: privateDial, ResponseHeaderTimeout: askTime}},
		public: &http.Client{Timeout: askTime, CheckRedirect: noRedirect,
			Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: askTime}},
	}
}

// Checked is what a check found: what the endpoint speaks, its models, and what went wrong, if anything did.
type Checked struct {
	Formats Formats
	Models  []Model
	Problem string
}

// send makes one request to base+path with the key, as both formats take one (a bearer token, Anthropic's x-api-key);
// its status and up to answerMax of its answer, or 0 when it didn't answer.
func (c *Checker) send(ctx context.Context, method, base, path, key string, body []byte) (int, []byte) {
	client := c.public
	if strings.HasPrefix(base, "http://") {
		client = c.private
	}
	var reader io.Reader = http.NoBody
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return 0, nil
	}
	if body != nil {
		request.Header.Set("content-type", "application/json")
	}
	request.Header.Set("anthropic-version", "2023-06-01")
	if key != "" {
		request.Header.Set("authorization", "Bearer "+key)
		request.Header.Set("x-api-key", key)
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil
	}
	defer func() { _ = response.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(response.Body, answerMax))
	return response.StatusCode, answer
}

// The bodies that tell whether an endpoint speaks a format without running a model: no model, no messages. One that
// speaks it refuses them as invalid; one that doesn't has no such route.
var probes = []struct {
	path string
	body []byte
	set  func(*Formats)
}{
	{"/v1/messages", []byte(`{"max_tokens":1,"messages":[]}`), func(f *Formats) { f.AnthropicMessages = true }},
	{"/v1/responses", []byte(`{"max_output_tokens":1,"input":[]}`), func(f *Formats) { f.OpenAIResponses = true }},
	{"/v1/chat/completions", []byte(`{"max_tokens":1,"messages":[]}`), func(f *Formats) { f.ChatCompletions = true }},
}

// speaks is whether an endpoint answered a probe as one that speaks its format: it checked the request and refused
// it as invalid (400, 422), or one of its handlers said what was wrong in an error object even with 404, as Ollama
// does of a model it hasn't. A route it lacks answers 404 in plain text or as a framework's {"detail": "Not Found"};
// 405, a refused key (401, 403, which says nothing of the route) and anything else count as not speaking it.
func speaks(status int, answer []byte) bool {
	switch status {
	case http.StatusOK, http.StatusBadRequest, http.StatusUnprocessableEntity:
		return true
	case http.StatusNotFound:
		var body struct {
			Error json.RawMessage `json:"error"`
		}
		return json.Unmarshal(answer, &body) == nil && len(body.Error) > 0 && body.Error[0] == '{'
	}
	return false
}

// modelList is a model list as OpenAI's and Anthropic's formats both give it (data[].id), with the context servers add
// where they add it: vLLM's and SGLang's max_model_len, llama-server's meta.n_ctx_train, a gateway's context_length.
type modelList struct {
	Data []struct {
		ID            string `json:"id"`
		MaxModelLen   int    `json:"max_model_len"`
		ContextLength int    `json:"context_length"`
		Meta          struct {
			NCtxTrain int `json:"n_ctx_train"`
		} `json:"meta"`
	} `json:"data"`
}

// Check asks the endpoint at base its models (GET /v1/models) and which formats it speaks, with key when it has one.
func (c *Checker) Check(ctx context.Context, base, key string) Checked {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	checked := Checked{Models: []Model{}}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wg.Go(func() {
		status, answer := c.send(ctx, http.MethodGet, base, "/v1/models", key, nil)
		var list modelList
		switch {
		case status == 0:
			checked.Problem = "It didn't answer at " + base + "."
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			checked.Problem = "It refused the key: give it the right one, or none."
		case status == http.StatusOK && json.Unmarshal(answer, &list) == nil:
			for _, m := range list.Data {
				if m.ID == "" || len(m.ID) > modelChars || len(checked.Models) == ModelsMax {
					continue
				}
				context := m.MaxModelLen
				if context == 0 {
					context = max(m.ContextLength, m.Meta.NCtxTrain)
				}
				if context < 1 || context > contextMax {
					context = 0 // no model's window: unknown, as where the endpoint doesn't say
				}
				checked.Models = append(checked.Models, Model{ID: m.ID, ContextTokens: context})
			}
		default:
			checked.Problem = "It doesn't list its models at /v1/models: give a model's id as the endpoint names it."
		}
	})
	for _, probe := range probes {
		wg.Go(func() {
			if speaks(c.send(ctx, http.MethodPost, base, probe.path, key, probe.body)) {
				mu.Lock()
				probe.set(&checked.Formats)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return checked
}
