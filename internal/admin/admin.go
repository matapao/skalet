// Package admin is Skalet's own MCP server, over stdio (skalet mcp): for an agent, or another Skalet, that installs,
// starts and checks the apps of a Skalet, changes its settings, and reads its skills, with the tools the parts of its
// build add in files of their own. It is an owner surface that never listens on a port: locally an agent runs
// `skalet mcp`, and on another computer `ssh you@box skalet mcp`, where the person's own SSH is the way in. It acts
// only through the launcher's own API on loopback, as the CLI's commands do, so it can do nothing the launcher's owner
// couldn't; each tool that changes something says so in MCP's annotations, for the runtime's own permission prompts.
// Signing a runtime in happens only in skalet.app, by the person: no tool takes it.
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
	// answerMax bounds what the launcher's answer is read to, as the CLI reads it: an app's log is the largest.
	answerMax = 8 << 20
	// logLines is how many of an app's last log lines app_logs gives when not told; the schema allows up to 2000.
	logLines = 200
)

// versions are the MCP versions this server speaks, newest first, as Skalet's other MCP servers do.
var versions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// instructions is what an agent reads first of this server: Skalet's own, then what the parts of its build add (about).
func instructions() string {
	return strings.Join(append([]string{"Skalet on this computer, or on the one you reached it on over SSH: its apps " +
		"(install, update, remove, start, stop, their logs), its settings and its runtimes' state. Tools named " +
		"<app>__<tool> are an app's own, for the apps the owner turned them on for. Tools that change something say " +
		"so. Signing a runtime in happens only in skalet.app, by the person. The skills (resources) say how to build " +
		"an app for Skalet."}, about...), " ")
}

// about is what the parts of this build add to the instructions, as their own files add their tools.
var about []string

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
}

// Serve reads one JSON-RPC message a line from in and answers each request on out, until in ends or ctx is done.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out = out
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
	if !m.IsRequest() {
		return // a notification (initialized, cancelled) or a response: nothing to answer
	}
	result, failure := s.call(ctx, m)
	if failure != nil {
		s.write(jsonrpc.Failure(m.ID, failure))
		return
	}
	s.write(jsonrpc.Result(m.ID, result))
}

func (s *Server) call(ctx context.Context, m *jsonrpc.Message) (any, *jsonrpc.Error) {
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(m.Params, &p)
		agreed := versions[1]
		if slices.Contains(versions, p.ProtocolVersion) {
			agreed = p.ProtocolVersion
		}
		return map[string]any{"protocolVersion": agreed,
			"capabilities": map[string]any{"tools": map[string]any{}, "resources": map[string]any{}},
			"serverInfo":   map[string]any{"name": "skalet", "version": version.Version},
			"instructions": instructions()}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		list, err := listed()
		if err != nil {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidRequest, "This Skalet's tools can't be listed.")
		}
		return map[string]any{"tools": append(list, s.appToolList(ctx)...)}, nil // apps' own, those turned on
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
		list := []map[string]string{}
		for _, guide := range skills.Guides() {
			list = append(list, map[string]string{"uri": guide.URI, "name": guide.Name, "mimeType": "text/markdown",
				"description": guide.Description})
		}
		return map[string]any{"resources": append(list, s.appSkills(ctx)...)}, nil
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(m.Params, &p)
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
