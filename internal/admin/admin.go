// Package admin is Skalet's own MCP server, over stdio (skalet mcp): for an agent that installs, updates, removes and
// checks the apps of a Skalet, changes its settings, and reads its skills, with the tools the parts of its build add in
// files of their own. It is an owner surface that never listens on a port: locally an agent runs
// `skalet mcp`, and on another computer `ssh you@box skalet mcp`, where the person's own SSH is the way in. It acts
// only through the launcher's own API on loopback, as the CLI's commands do, so it can do nothing the launcher's owner
// couldn't; each tool that changes something says so in MCP's annotations, for the runtime's own permission prompts.
// Signing a runtime in happens only in the web launcher, by the person: no tool takes it.
package admin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/skills"
)

// The limits of one session.
const (
	// lineMax bounds one message: a tool call's arguments are a few KB, so a megabyte is no agent's request.
	lineMax = 1 << 20
	// callTime bounds one call to the launcher: an install unpacks and checks a package, the CLI's own bound.
	callTime = 5 * time.Minute
	// answerMax bounds what the launcher's answer is read to, as the CLI reads it: a connector's result is the largest.
	answerMax = 8 << 20
)

// versions are the MCP versions this server speaks, newest first, as Skalet's other MCP servers do.
var versions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// Server is one session of Skalet's MCP server.
type Server struct {
	// Find gives the running Skalet's launcher, found again for each call: it may start or stop during the session.
	Find func(ctx context.Context) (string, bool)
	// Platform is this computer's, as manifests name it.
	Platform string
	// Owner calls the launcher with the owner's token, which Skalet's service asks for, sent only to a Skalet that
	// proves it holds its hash (internal/owner); nil is a client with no token, for a Skalet run as the person.
	Owner *owner.Client

	mu  sync.Mutex
	out io.Writer
	// elicits is whether the client declared elicitation, so a connection's question goes to it (connections.go):
	// asked are its questions waiting for an answer, by their ids, asks counts them, calls are those that may ask,
	// each run beside the session's reading, within slots, and ended closes when the client's input ends.
	elicits bool
	asked   map[string]chan *jsonrpc.Message
	asks    int
	calls   sync.WaitGroup
	slots   chan struct{}
	ended   chan struct{}
}

// Serve reads one JSON-RPC message a line from in and answers each request on out, until in ends or ctx is done.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out, s.asked, s.slots, s.ended = out, map[string]chan *jsonrpc.Message{}, make(chan struct{}, callsAtOnce), make(chan struct{})
	defer s.calls.Wait()
	defer close(s.ended)
	reader := bufio.NewReaderSize(in, 64<<10)
	for ctx.Err() == nil {
		line, tooLong, err := readLine(reader)
		if tooLong {
			s.write(jsonrpc.Failure(nil, jsonrpc.Invalid(jsonrpc.InvalidRequest, "A message over a megabyte isn't taken.")))
		} else if len(bytes.TrimSpace(line)) > 0 {
			s.handle(ctx, line)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

// readLine reads one line, whole, or says it was over lineMax, having read past it.
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > lineMax {
			tooLong, line = true, nil
		} else if !tooLong {
			line = append(line, chunk...)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, tooLong, err
		}
	}
}

func (s *Server) write(message []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.out.Write(append(message, '\n'))
}

func (s *Server) handle(ctx context.Context, line []byte) {
	m, err := jsonrpc.Parse(line)
	if err != nil {
		s.write(jsonrpc.Failure(nil, jsonrpc.Invalid(jsonrpc.ParseError, "That isn't a JSON-RPC 2.0 message.")))
		return
	}
	if m.Method == "" {
		s.answered(m) // the client's answer to a question of this server's
		return
	}
	if !m.IsRequest() {
		return // a notification (initialized, cancelled): nothing to answer
	}
	if !s.mayAsk(m) {
		s.reply(ctx, m)
		return
	}
	select {
	case s.slots <- struct{}{}:
	default:
		s.write(jsonrpc.Failure(m.ID, jsonrpc.Invalid(jsonrpc.InvalidRequest, "Too many calls at once: wait for one to end.")))
		return
	}
	s.calls.Go(func() {
		defer func() { <-s.slots }()
		s.reply(ctx, m)
	})
}

// reply answers a request: its result, or its failure, a connection's server's own error as it gave it.
func (s *Server) reply(ctx context.Context, m *jsonrpc.Message) {
	result, failure := s.call(ctx, m)
	if passed, ok := errors.AsType[refused](failure); ok && passed.provider != nil {
		data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": passed.provider})
		s.write(data)
		return
	}
	if failure != nil {
		known, ok := errors.AsType[*jsonrpc.Error](failure)
		if !ok {
			known = jsonrpc.Invalid(jsonrpc.InvalidParams, failure.Error())
		}
		s.write(jsonrpc.Failure(m.ID, known))
		return
	}
	s.write(jsonrpc.Result(m.ID, result))
}

func (s *Server) call(ctx context.Context, m *jsonrpc.Message) (any, error) {
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities    struct {
				Elicitation json.RawMessage `json:"elicitation"`
			} `json:"capabilities"`
		}
		_ = json.Unmarshal(m.Params, &p)
		agreed := versions[1]
		if slices.Contains(versions, p.ProtocolVersion) {
			agreed = p.ProtocolVersion
		}
		s.mu.Lock()
		s.elicits = formMode(p.Capabilities.Elicitation)
		s.mu.Unlock()
		return map[string]any{"protocolVersion": agreed,
			"capabilities": map[string]any{"tools": map[string]any{}, "resources": map[string]any{}, "prompts": map[string]any{}},
			"serverInfo":   map[string]any{"name": "skalet", "version": version.Version}}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		list, err := listed()
		if err != nil {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidRequest, "This Skalet's tools can't be listed.")
		}
		return map[string]any{"tools": append(list, s.connectorToolList(ctx)...)}, nil // those the owner offers
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "tools/call takes {name, arguments}.")
		}
		return s.tool(ctx, p.Name, p.Arguments), nil
	case "resources/list":
		list := []map[string]any{}
		for _, guide := range skills.Guides() {
			list = append(list, map[string]any{"uri": guide.URI, "name": guide.Name, "mimeType": "text/markdown",
				"description": guide.Description})
		}
		for _, skill := range s.appSkills(ctx) {
			list = append(list, map[string]any{"uri": skill["uri"], "name": skill["name"], "mimeType": skill["mimeType"], "description": skill["description"]})
		}
		resources, _ := s.connectionResources(ctx)
		return map[string]any{"resources": append(list, resources...)}, nil
	case "resources/templates/list":
		_, templates := s.connectionResources(ctx)
		return map[string]any{"resourceTemplates": templates}, nil
	case "prompts/list":
		return s.connectionPrompts(ctx), nil
	case "prompts/get":
		return s.connectionPrompt(ctx, m.Params)
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if strings.HasPrefix(p.URI, gateway.ConnectionResources) {
			return s.readConnection(ctx, p.URI)
		}
		for _, guide := range skills.Guides() {
			if guide.URI == p.URI {
				return map[string]any{"contents": []map[string]string{{"uri": p.URI, "mimeType": "text/markdown", "text": guide.Text}}}, nil
			}
		}
		if strings.HasPrefix(p.URI, "skalet://apps/") {
			text, err := s.readAppSkill(ctx, p.URI)
			if words, ok := errors.AsType[said](err); ok {
				return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, words.text)
			}
			if err == nil {
				return map[string]any{"contents": []map[string]string{{"uri": p.URI, "mimeType": "text/markdown", "text": text}}}, nil
			}
		}
		return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "No resource "+p.URI+".")
	}
	return nil, jsonrpc.Invalid(jsonrpc.MethodNotFound, "No method "+m.Method+".")
}
