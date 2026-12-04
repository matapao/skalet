package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"skalet.app/skalet/internal/appdoor"
)

// The bounds of a request to an MCP server.
const (
	// mcpTime bounds one request of a connection's, with the listings that check its catalog first; each question its
	// server may ask adds askTime, a person's.
	mcpTime = 60 * time.Second
	// sessionIDMax bounds an older server's session id, which goes back in every request's headers.
	sessionIDMax = 1024
	// refusalMax bounds what Skalet reads of a refusal (an HTTP status that isn't 2xx) for the JSON-RPC error in it.
	refusalMax = 64 << 10
)

// mcpSession is one request's session with an MCP server: its discovery or call, with the listings that check its
// catalog first. With a 2026-07-28 server it is no session at all, each request carrying its version and Skalet's
// capabilities (mcp_modern.go); an older one gives an id, which Skalet ends with the request.
type mcpSession struct {
	endpoint           *url.URL
	post               *url.URL
	token, version, id string
	next               int
	events             *bufio.Scanner
	stream             io.Closer // the sse transport's, which the session ends with
	// modern is a session with a 2026-07-28 server; caps are the server's capabilities, as it declared them, and params
	// its tools' parameters that go in headers too (x-mcp-header).
	modern bool
	caps   *capabilities
	params map[string][]headerParam
	// ask answers the server's questions, and asked counts their rounds.
	ask   Asker
	asked int
}

type capabilities struct {
	Tools     json.RawMessage `json:"tools"`
	Resources json.RawMessage `json:"resources"`
	Prompts   json.RawMessage `json:"prompts"`
}

// offered is whether a server declared a capability: an object, even an empty one.
func offered(capability json.RawMessage) bool {
	return len(capability) > 0 && string(capability) != "null"
}

// TransportRequest is Skalet's transport to a connection, by its kind: an MCP server's (http, or the older sse), a
// REST endpoint's or an api connector's.
func TransportRequest(ctx context.Context, req Request) (json.RawMessage, error) {
	if req.Kind == "rest" {
		return REST(ctx, req)
	}
	if req.Kind == "api" {
		return API(ctx, req)
	}
	if err := validate(Definition{ID: "mcp", Kind: req.Kind, URL: req.URL}, ""); err != nil || req.Bearer != "" && !wellFormed(req.Bearer) {
		return nil, ErrUnavailable
	}
	bound := mcpTime
	if req.Ask != nil {
		bound += askRounds * askTime
	}
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	endpoint, err := url.Parse(req.URL)
	if err != nil {
		return nil, ErrUnavailable
	}
	s := &mcpSession{endpoint: endpoint, post: endpoint, token: req.Bearer, ask: req.Ask}
	defer s.close(ctx)
	instructions, err := s.open(ctx, req.Kind)
	if err != nil {
		return nil, err
	}
	catalog, err := s.catalog(ctx, instructions, req.Action == "discover" || req.Action == "resources")
	if err != nil {
		return nil, err
	}
	if req.Action == "discover" {
		return json.Marshal(catalog)
	}
	if catalog.Fingerprint != req.Fingerprint {
		return nil, ErrChanged
	}
	switch req.Action {
	case "resources":
		return json.Marshal(Listing{Resources: orEmpty(catalog.Resources), Templates: orEmpty(catalog.Templates)})
	case "call":
		var object map[string]json.RawMessage
		if !slices.ContainsFunc(catalog.Tools, func(t Tool) bool { return t.Name == req.Tool }) || json.Unmarshal(req.Arguments, &object) != nil || object == nil {
			return nil, ErrChanged
		}
		return s.exchange(ctx, "tools/call", map[string]any{"name": req.Tool, "arguments": req.Arguments}, req.Tool, s.paramHeaders(req.Tool, req.Arguments))
	case "read":
		if !catalog.Readable || !resourceAddress(req.URI) {
			return nil, ErrChanged
		}
		return s.exchange(ctx, "resources/read", map[string]any{"uri": req.URI}, req.URI, nil)
	case "prompt":
		if _, ok := catalog.Prompt(req.Prompt); !ok {
			return nil, ErrChanged
		}
		params := map[string]any{"name": req.Prompt}
		if len(req.Arguments) > 0 {
			params["arguments"] = req.Arguments
		}
		return s.exchange(ctx, "prompts/get", params, req.Prompt, nil)
	}
	return nil, ErrChanged
}

// open begins the session: a server at an http address is asked first whether it speaks 2026-07-28, and one that
// doesn't, or an sse one, is initialized as MCP's older versions are. Its answer is the server's instructions.
func (s *mcpSession) open(ctx context.Context, kind string) (string, error) {
	if kind == "http" {
		instructions, modern, err := s.discover(ctx)
		if err != nil || modern {
			return instructions, err
		}
	}
	version := legacyVersions[0]
	if kind == "sse" {
		version = "2024-11-05"
		res, err := s.request(ctx, http.MethodGet, s.endpoint, nil, nil) //nolint:bodyclose // the session's stream, closed with it (close)
		if err != nil {
			return "", err
		}
		s.stream = res.Body
		if err := s.openStream(res.Body); err != nil {
			return "", err
		}
	}
	declared := map[string]any{}
	if s.ask != nil {
		declared["elicitation"] = map[string]any{"form": map[string]any{}}
	}
	init, err := s.rpc(ctx, "initialize", map[string]any{"protocolVersion": version, "capabilities": declared, "clientInfo": clientInfo}, false, "", nil)
	if err != nil {
		return "", err
	}
	var hello struct {
		ProtocolVersion string        `json:"protocolVersion"`
		Instructions    string        `json:"instructions"`
		Capabilities    *capabilities `json:"capabilities"`
	}
	if json.Unmarshal(init, &hello) != nil || !slices.Contains(legacyVersions, hello.ProtocolVersion) {
		return "", ErrUnavailable
	}
	s.version, s.caps = hello.ProtocolVersion, hello.Capabilities
	if _, err := s.rpc(ctx, "notifications/initialized", nil, true, "", nil); err != nil {
		return "", err
	}
	return hello.Instructions, nil
}

// request sends one HTTP request of the session's. A 401 is the server's challenge; any other status but 2xx is a
// refusal, the JSON-RPC error in it when it has one.
func (s *mcpSession) request(ctx context.Context, method string, endpoint *url.URL, data []byte, header http.Header) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, endpoint.String(), bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnavailable
	}
	maps.Copy(r.Header, header)
	r.Header.Set("Accept", "application/json, text/event-stream")
	if method == http.MethodGet {
		r.Header.Set("Accept", "text/event-stream")
	}
	if data != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if s.id != "" {
		r.Header.Set("Mcp-Session-Id", s.id)
	}
	if s.version != "" {
		r.Header.Set("MCP-Protocol-Version", s.version)
	}
	if s.token != "" {
		r.Header.Set("Authorization", "Bearer "+s.token)
	}
	res, err := restHTTP.Do(r) // #nosec G704 -- validated owner endpoint, same-origin SSE target, redirects disabled
	if err != nil {
		return nil, ErrUnavailable
	}
	if res.StatusCode == http.StatusUnauthorized {
		_ = res.Body.Close()
		return nil, &challenged{header: strings.Join(res.Header.Values("WWW-Authenticate"), ", ")}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(io.LimitReader(res.Body, refusalMax))
		var refused struct {
			Error *RPCError `json:"error"`
		}
		if json.Unmarshal(body, &refused) == nil && refused.Error != nil {
			refused.Error.status = res.StatusCode
			return nil, refused.Error
		}
		return nil, httpStatus(res.StatusCode)
	}
	return res, nil
}

// streamed is whether a response is an event stream.
func streamed(res *http.Response) bool {
	kind, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	return strings.EqualFold(strings.TrimSpace(kind), "text/event-stream")
}

func scanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(io.LimitReader(r, appdoor.MaxPacket+1))
	sc.Buffer(make([]byte, 4096), appdoor.MaxPacket)
	return sc
}
func event(sc *bufio.Scanner) (string, []byte, error) {
	var data bytes.Buffer
	name := "message"
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if data.Len() > 0 {
				return name, bytes.TrimSuffix(data.Bytes(), []byte{'\n'}), nil
			}
			name = "message"
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			data.WriteString(value)
			data.WriteByte('\n')
		}
		if data.Len() > appdoor.MaxPacket {
			return "", nil, ErrNoReply
		}
	}
	return "", nil, ErrNoReply
}

func (s *mcpSession) openStream(body io.Reader) error {
	s.events = scanner(body)
	name, data, err := event(s.events)
	if err != nil || name != "endpoint" {
		return ErrUnavailable
	}
	post, err := s.endpoint.Parse(string(data))
	if err != nil || post.User != nil || post.Fragment != "" || !strings.EqualFold(post.Scheme, s.endpoint.Scheme) || !strings.EqualFold(post.Host, s.endpoint.Host) {
		return ErrUnavailable
	}
	s.post = post
	return nil
}

// close ends an older server's session: its stream, or the id it gave.
func (s *mcpSession) close(ctx context.Context) {
	if s.stream != nil {
		_ = s.stream.Close()
	}
	if s.events == nil && s.id != "" {
		if reply, err := s.request(ctx, "DELETE", s.endpoint, nil, nil); err == nil {
			_ = reply.Body.Close()
		}
	}
}
