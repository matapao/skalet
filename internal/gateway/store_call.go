package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"skalet.app/skalet/internal/appdoor"
)

// argumentsMax bounds a call's arguments, or a prompt's: an agent's request, not a file, which goes by a resource.
const argumentsMax = 1 << 20

// callPacket is what the Door sees of a request to a connection, and passes as its owner approved it: the address,
// and the tool and its arguments, the resource read, or the prompt and its arguments.
type callPacket struct {
	URL       string          `json:"url"`
	Tool      string          `json:"tool,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	URI       string          `json:"uri,omitempty"`
	Prompt    string          `json:"prompt,omitempty"`
}

// crossing is one request a caller makes of a connection: its transport's action, what the Door names it, what it
// sends, and whether the connection's catalog has what it names.
type crossing struct {
	action, operation string
	packet            callPacket
	known             func(saved) bool
	ask               Asker
}

// Call binds the approved operation to its connector definition, sign-in and live turn. A changed/disabled connection
// cancels it. An MCP server may ask a question in the middle of it, which ask answers when it is not nil.
func (s *Store) Call(ctx context.Context, id, tool string, args json.RawMessage, app string, door *appdoor.Gate, revision string, ask Asker) (json.RawMessage, error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	var object map[string]json.RawMessage
	if len(args) > argumentsMax || json.Unmarshal(args, &object) != nil || object == nil {
		return nil, errors.New("expected JSON object arguments")
	}
	return s.cross(ctx, id, app, door, revision, crossing{action: "call", operation: tool, ask: ask,
		packet: callPacket{Tool: tool, Arguments: args},
		known:  func(r saved) bool { return slices.ContainsFunc(r.Tools, func(t Tool) bool { return t.Name == tool }) }})
}

// Read reads one of an MCP connection's resources by its address (resources/read), as a call goes: through the Door
// when there is one, with the connection's sign-in, and sent once it leaves. Its answer is the server's, whole.
func (s *Store) Read(ctx context.Context, id, uri, app string, door *appdoor.Gate, revision string, ask Asker) (json.RawMessage, error) {
	if !resourceAddress(uri) {
		return nil, errors.New("a resource's address is an absolute URI, within 8 KiB")
	}
	return s.cross(ctx, id, app, door, revision, crossing{action: "read", operation: "resources/read", ask: ask,
		packet: callPacket{URI: uri}, known: func(r saved) bool { return r.Readable }})
}

// Prompt gets one of an MCP connection's prompts with its arguments (prompts/get), as a call goes. Its answer is the
// server's, whole.
func (s *Store) Prompt(ctx context.Context, id, name string, args map[string]string, app string, door *appdoor.Gate, revision string, ask Asker) (json.RawMessage, error) {
	var raw json.RawMessage
	if len(args) > 0 {
		var err error
		if raw, err = json.Marshal(args); err != nil || len(raw) > argumentsMax {
			return nil, errors.New("a prompt's arguments are strings, within 1 MiB")
		}
	}
	return s.cross(ctx, id, app, door, revision, crossing{action: "prompt", operation: "prompts/get", ask: ask,
		packet: callPacket{Prompt: name, Arguments: raw},
		known:  func(r saved) bool { _, ok := r.Prompt(name); return ok }})
}

// Prompts are an enabled MCP connection's prompts, as its server defined them when the owner saw it at revision.
func (s *Store) Prompts(id, revision string) ([]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok || !r.Enabled || revision != "" && revision != r.Revision {
		return nil, ErrUnavailable
	}
	return slices.Clone(r.Prompts), nil
}

// Resources lists an enabled MCP connection's resources now, with its resource templates, after its catalog is found
// unchanged since the owner saw it at revision. A listing passes no Door: it carries nothing of the caller's.
func (s *Store) Resources(ctx context.Context, id, revision string) (Listing, error) {
	s.mu.Lock()
	r, ok := s.records[id]
	life := s.scopes[id]
	s.mu.Unlock()
	if !ok || life == nil || !r.Enabled || !r.Readable || revision != "" && revision != r.Revision {
		return Listing{}, ErrUnavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(life, cancel) //nolint:contextcheck // Connector revocation also cancels the caller-derived context.
	defer stop()
	raw, err := s.dispatch(ctx, r, Request{Action: "resources", Kind: r.Kind, URL: r.URL, Bearer: r.Bearer, Fingerprint: r.Fingerprint})
	if errors.Is(err, errNotSent) {
		return Listing{}, err
	}
	var listing Listing
	if err != nil || len(raw) > catalogMax || json.Unmarshal(raw, &listing) != nil || len(listing.Resources) > resourcesMax ||
		len(listing.Templates) > templatesMax {
		return Listing{}, errors.Join(ErrNoReply, ErrUnavailable)
	}
	for _, item := range listing.Resources {
		if !listedResource(item) {
			return Listing{}, errors.Join(ErrNoReply, ErrUnavailable)
		}
	}
	listing.Resources, listing.Templates = orEmpty(listing.Resources), orEmpty(listing.Templates)
	return listing, nil
}

// orEmpty is list, or an empty one for none: a listing says [] where there is nothing.
func orEmpty(list []json.RawMessage) []json.RawMessage {
	if list == nil {
		return []json.RawMessage{}
	}
	return list
}

// cross sends one request a caller makes of a connection: through the Door when there is one, as its owner approved
// it, with the connection's sign-in, within its life and the per-minute bound of an api connection's description.
// A failure before it leaves is errNotSent's; after, it counts as sent (ErrNoReply), the provider's own error with it.
func (s *Store) cross(ctx context.Context, id, app string, door *appdoor.Gate, revision string, x crossing) (json.RawMessage, error) {
	s.mu.Lock()
	r, ok := s.records[id]
	life := s.scopes[id]
	s.mu.Unlock()
	if !ok || life == nil || !r.Enabled || (revision != "" && revision != r.Revision) || !x.known(r) || !r.UsableBy(app) {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(life, cancel) //nolint:contextcheck // Connector revocation also cancels the caller-derived context.
	defer stop()
	route := appdoor.Route{App: app, Direction: appdoor.Out, Peer: id, Operation: x.operation, Exchange: appdoor.ID()}
	packet := x.packet
	packet.URL = r.URL
	if door != nil {
		raw, err := json.Marshal(packet)
		if err != nil {
			return nil, err
		}
		approved, err := door.Pass(ctx, route, raw)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(approved, &packet); err != nil {
			return nil, err
		}
	}
	if ctx.Err() != nil || life.Err() != nil {
		return nil, ErrChanged
	}
	req := Request{Action: x.action, Kind: r.Kind, URL: packet.URL, Bearer: r.Bearer, Fingerprint: r.Fingerprint, Tool: packet.Tool,
		Arguments: packet.Arguments, URI: packet.URI, Prompt: packet.Prompt, Ask: asking(door, route, x.ask)}
	if r.Kind == "api" {
		if err := s.prepare(ctx, r, &req); err != nil {
			return nil, err
		}
	}
	result, err := s.dispatch(ctx, r, req)
	if errors.Is(err, errNotSent) {
		return nil, err
	}
	replied, _ := errors.AsType[*RPCError](err)
	if replied != nil {
		result, err = json.Marshal(replied)
	}
	if err != nil {
		return nil, errors.Join(ErrNoReply, ErrUnavailable)
	}
	if ctx.Err() != nil || life.Err() != nil {
		return nil, errors.Join(ErrNoReply, ErrChanged)
	}
	if len(result) > appdoor.MaxPacket || !json.Valid(result) {
		return nil, errors.Join(ErrNoReply, ErrUnavailable)
	}
	if door != nil {
		route.Direction = appdoor.In
		if result, err = door.Pass(ctx, route, result); err != nil {
			return nil, errors.Join(ErrNoReply, err)
		}
	}
	if replied != nil {
		return nil, errors.Join(ErrNoReply, replied)
	}
	return result, nil
}
