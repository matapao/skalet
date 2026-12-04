package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"skalet.app/skalet/internal/appdoor"
)

// RPCError is a JSON-RPC error an MCP server answered a request with, as it sent it: a resource it hasn't, a prompt's
// arguments it refuses. A request it answers counts as sent.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
	status  int             // the HTTP status it came with
}

func (e *RPCError) Error() string { return "the MCP server answered with an error: " + e.Message }

// httpStatus is a refusal without a JSON-RPC error in it.
type httpStatus int

func (e httpStatus) Error() string { return fmt.Sprintf("the MCP server answered HTTP %d", int(e)) }

// rpc sends one request, or a notification, and reads its answer: a 2xx's JSON, or its event stream's, or the sse
// transport's. On a stream an older server may ask something first, which Skalet answers (answer); a 2026 server
// sends nothing but notifications there. name is the tool, resource or prompt a 2026 request names in its headers, and
// header the others it carries.
func (s *mcpSession) rpc(ctx context.Context, method string, params map[string]any, notify bool, name string, header http.Header) (json.RawMessage, error) {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if s.modern {
		params = maps.Clone(params)
		if params == nil {
			params = map[string]any{}
		}
		params["_meta"] = s.meta()
	}
	if params != nil {
		msg["params"] = params
	}
	id := 0
	if !notify {
		s.next++
		id = s.next
		msg["id"] = id
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return nil, ErrUnavailable
	}
	res, err := s.request(ctx, http.MethodPost, s.post, data, s.header(method, name, header))
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if method == "initialize" && s.events == nil {
		s.id = res.Header.Get("Mcp-Session-Id")
		if len(s.id) > sessionIDMax {
			return nil, ErrUnavailable
		}
	}
	if notify {
		return nil, nil
	}
	sc := s.events
	if sc == nil && streamed(res) {
		sc = scanner(res.Body)
	}
	for {
		packet, err := message(sc, res.Body)
		if err != nil {
			return nil, err
		}
		var m struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
			Result  json.RawMessage `json:"result"`
			Error   *RPCError       `json:"error"`
		}
		if json.Unmarshal(packet, &m) != nil || m.JSONRPC != "2.0" {
			return nil, ErrNoReply
		}
		switch {
		case m.Method != "" && len(m.ID) == 0 && sc != nil:
			continue // a notification: progress, a log line
		case m.Method != "" && sc != nil && !s.modern:
			if err := s.answer(ctx, m.ID, m.Method, m.Params); err != nil {
				return nil, err
			}
			continue
		case string(m.ID) != strconv.Itoa(id):
			return nil, ErrNoReply
		case m.Error != nil:
			m.Error.status = res.StatusCode
			return nil, m.Error
		case len(m.Result) == 0:
			return nil, ErrNoReply
		}
		return m.Result, nil
	}
}

// message is the next message of a response: its event stream's next, or its body, whole.
func message(sc *bufio.Scanner, body io.Reader) ([]byte, error) {
	if sc == nil {
		packet, err := appdoor.ReadPacket(body)
		if err != nil {
			return nil, ErrNoReply
		}
		return packet, nil
	}
	for {
		name, data, err := event(sc)
		if err != nil {
			return nil, err
		}
		if name == "message" {
			return data, nil
		}
	}
}

// answer answers a request an older server makes on its stream: ping, and its questions (elicitation/create), as
// the session answers them, within askRounds; sampling, roots and anything else Skalet never declared it hasn't.
func (s *mcpSession) answer(ctx context.Context, id json.RawMessage, method string, params json.RawMessage) error {
	if len(id) == 0 || id[0] != '"' && id[0] != '-' && (id[0] < '0' || id[0] > '9') {
		return ErrNoReply
	}
	reply := map[string]any{"jsonrpc": "2.0", "id": id}
	switch method {
	case "ping":
		reply["result"] = map[string]any{}
	case "elicitation/create":
		s.asked++
		request, err := json.Marshal(map[string]any{"method": method, "params": params})
		if err != nil || s.asked > askRounds {
			reply["result"] = declined
		} else {
			reply["result"] = s.question(ctx, request)
		}
	default:
		reply["error"] = map[string]any{"code": -32601, "message": "Skalet takes no such request from a connection."}
	}
	data, err := json.Marshal(reply)
	if err != nil {
		return ErrNoReply
	}
	res, err := s.request(ctx, http.MethodPost, s.post, data, nil)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

// exchange sends a request that may need input: a 2026 server answers input_required with the questions it asks
// (MCP's multi-round requests), and Skalet sends the request again, with a new id, the answers and the server's state
// as it gave it, within askRounds. It asked for nothing but elicitation, which is all a server may ask for: Skalet
// declares no sampling and no roots.
func (s *mcpSession) exchange(ctx context.Context, method string, params map[string]any, name string, header http.Header) (json.RawMessage, error) {
	for {
		result, err := s.rpc(ctx, method, params, false, name, header)
		if err != nil || !s.modern {
			return result, err
		}
		var answer struct {
			ResultType    string                     `json:"resultType"`
			InputRequests map[string]json.RawMessage `json:"inputRequests"`
			RequestState  *string                    `json:"requestState"`
		}
		if json.Unmarshal(result, &answer) != nil {
			return nil, ErrNoReply
		}
		switch answer.ResultType {
		case "", "complete":
			return result, nil
		case "input_required":
		default:
			return nil, ErrNoReply
		}
		s.asked++
		if s.asked > askRounds || len(answer.InputRequests) > roundRequests || len(answer.InputRequests) == 0 && answer.RequestState == nil {
			return nil, ErrNoReply
		}
		responses := map[string]json.RawMessage{}
		for _, key := range slices.Sorted(maps.Keys(answer.InputRequests)) {
			request := answer.InputRequests[key]
			if named(request, "method") != "elicitation/create" {
				return nil, ErrNoReply
			}
			responses[key] = s.question(ctx, request)
		}
		params = maps.Clone(params)
		delete(params, "inputResponses")
		delete(params, "requestState")
		if len(responses) > 0 {
			params["inputResponses"] = responses
		}
		if answer.RequestState != nil {
			params["requestState"] = *answer.RequestState
		}
	}
}
