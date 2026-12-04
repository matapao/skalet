package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"skalet.app/skalet/internal/jsonschema"
)

// MCP 2026-07-28, as Skalet speaks it as a client: no session and no initialize. Skalet asks the server what it
// speaks (server/discover); each request carries its version and Skalet's capabilities in its _meta, and its method
// and what it names in headers (Mcp-Method, Mcp-Name), with the tool parameters its schema marks (x-mcp-header). A
// server that answers as an older one does is initialized instead.
const modernVersion = "2026-07-28"

// legacyVersions are the versions an older server may agree on in initialize, newest first.
var legacyVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// clientInfo is how Skalet names itself to a server.
var clientInfo = map[string]string{"name": "skalet", "version": "1"}

// 2026-07-28's own errors: a server that answers one of these speaks it, though it refused the request.
const (
	headerMismatch     = -32020
	missingCapability  = -32021
	unsupportedVersion = -32022
)

// discover asks a server what it speaks: true, with its instructions, when it speaks 2026-07-28, which the session
// then does; false when its answer is an older server's, which is initialized instead.
func (s *mcpSession) discover(ctx context.Context) (string, bool, error) {
	s.modern, s.version = true, modernVersion
	result, err := s.rpc(ctx, "server/discover", nil, false, "", nil)
	var found struct {
		ResultType        string        `json:"resultType"`
		SupportedVersions []string      `json:"supportedVersions"`
		Capabilities      *capabilities `json:"capabilities"`
		Instructions      string        `json:"instructions"`
	}
	if err == nil && json.Unmarshal(result, &found) == nil && slices.Contains(found.SupportedVersions, modernVersion) &&
		(found.ResultType == "" || found.ResultType == "complete") {
		s.caps = found.Capabilities
		return found.Instructions, true, nil
	}
	s.modern, s.version = false, ""
	if err == nil || older(err) {
		return "", false, nil
	}
	return "", false, err
}

// older is whether err is how an older server answers a request it doesn't know before initialize: a status of 400,
// 404 or 405, a JSON-RPC error none of 2026's own, or an answer that isn't one. A server that knows 2026 but not
// 2026-07-28 is older when it lists an older version it speaks.
func older(err error) bool {
	if e, ok := errors.AsType[*RPCError](err); ok {
		if e.status >= 300 && e.status != 400 && e.status != 404 && e.status != 405 {
			return false
		}
		if e.Code == unsupportedVersion {
			var data struct {
				Supported []string `json:"supported"`
			}
			return json.Unmarshal(e.Data, &data) == nil && slices.ContainsFunc(data.Supported, func(v string) bool { return slices.Contains(legacyVersions, v) })
		}
		return e.Code != headerMismatch && e.Code != missingCapability
	}
	if status, ok := errors.AsType[httpStatus](err); ok {
		return status == 400 || status == 404 || status == 405
	}
	return errors.Is(err, ErrNoReply)
}

// meta is what every 2026 request carries in its params' _meta: the version, Skalet's capabilities (form-mode
// elicitation when the request has someone to ask, nothing else) and its name.
func (s *mcpSession) meta() map[string]any {
	declared := map[string]any{}
	if s.ask != nil {
		declared["elicitation"] = map[string]any{"form": map[string]any{}}
	}
	return map[string]any{
		"io.modelcontextprotocol/protocolVersion":    modernVersion,
		"io.modelcontextprotocol/clientCapabilities": declared,
		"io.modelcontextprotocol/clientInfo":         clientInfo,
	}
}

// header is the headers a request of the session's carries besides the transport's own: a 2026 request's method, the
// tool, resource or prompt it names, and extra, its tool's parameters.
func (s *mcpSession) header(method, name string, extra http.Header) http.Header {
	header := http.Header{}
	if !s.modern {
		return header
	}
	header.Set("Mcp-Method", headerValue(method))
	if name != "" {
		header.Set("Mcp-Name", headerValue(name))
	}
	maps.Copy(header, extra)
	return header
}

// headerValue is value as a 2026 header carries it: as it is when it is printable ASCII without spaces at its ends,
// otherwise its UTF-8 in base64 between =?base64? and ?=, as is a value that already looks so.
func headerValue(value string) string {
	plain := strings.Trim(value, " \t") == value && (!strings.HasPrefix(value, "=?base64?") || !strings.HasSuffix(value, "?="))
	for _, b := range []byte(value) {
		if b < 0x20 || b > 0x7e {
			plain = false
		}
	}
	if plain {
		return value
	}
	return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(value)) + "?="
}

// headerParam is one of a tool's parameters a 2026 server takes in a header too (x-mcp-header): the header's name,
// Mcp-Param- and this, and the properties that lead to the parameter in the arguments.
type headerParam struct {
	name string
	path []string
}

// headerName is a header's name (RFC 9110's token).
var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// headerParams are a tool's header parameters as its input schema marks them, and false when a mark isn't one MCP
// takes, for which a client leaves the tool out: a header's name, unique in the tool whatever its case, on a string,
// integer or boolean property reached from the schema through properties alone.
func headerParams(schema any) ([]headerParam, bool) {
	found := []headerParam{}
	seen := map[string]bool{}
	var walk func(node any, path []string, reached bool) bool
	walk = func(node any, path []string, reached bool) bool {
		switch v := node.(type) {
		case []any:
			for _, item := range v {
				if !walk(item, nil, false) {
					return false
				}
			}
		case map[string]any:
			if mark, ok := v["x-mcp-header"]; ok {
				name, isName := mark.(string)
				kind, _ := v["type"].(string)
				if !reached || len(path) == 0 || !isName || !headerName.MatchString(name) || seen[strings.ToLower(name)] ||
					kind != "string" && kind != "integer" && kind != "boolean" {
					return false
				}
				seen[strings.ToLower(name)] = true
				found = append(found, headerParam{name, slices.Clone(path)})
			}
			for key, value := range v {
				switch key {
				case "x-mcp-header", "const", "enum", "default", "examples": // values, not schemas
				case "properties":
					properties, _ := value.(map[string]any)
					for property, sub := range properties {
						if !walk(sub, append(slices.Clone(path), property), reached) {
							return false
						}
					}
				default:
					if !walk(value, nil, false) {
						return false
					}
				}
			}
		}
		return true
	}
	return found, walk(schema, nil, true)
}

// paramHeaders are the headers of a call's tool parameters, from its arguments: a string as it is, an integer in
// decimal, a boolean true or false; a parameter without a value of those has none.
func (s *mcpSession) paramHeaders(tool string, args json.RawMessage) http.Header {
	header := http.Header{}
	params := s.params[tool]
	if len(params) == 0 {
		return header
	}
	value, err := jsonschema.Decode(args)
	if err != nil {
		return header
	}
	for _, p := range params {
		v := value
		for _, key := range p.path {
			object, _ := v.(map[string]any)
			v = object[key]
		}
		var text string
		switch v := v.(type) {
		case string:
			text = v
		case bool:
			text = strconv.FormatBool(v)
		case json.Number:
			n, err := strconv.ParseInt(v.String(), 10, 64)
			if err != nil || n > 1<<53-1 || n < -(1<<53-1) {
				continue
			}
			text = strconv.FormatInt(n, 10)
		default:
			continue
		}
		header.Set("Mcp-Param-"+p.name, headerValue(text))
	}
	return header
}
