package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/jsonschema"
)

// The limits of an api connector's call, each with its reason.
const (
	// apiCallTime bounds one call, its answer read whole: an API that hasn't answered in a minute holds up an agent's
	// turn, and the call is then one that may have reached it.
	apiCallTime = 60 * time.Second
	// apiTargetMax bounds a call's address, its query included: many servers refuse a request line past 8 KiB, and a
	// call refused here never left.
	apiTargetMax = 8 << 10
)

// errNotSent marks a call that failed before its request left Skalet: nothing of it reached the API.
var errNotSent = errors.New("the call never left Skalet")

func notSent(err error) error { return fmt.Errorf("%w: %w", errNotSent, err) }

var apiHTTP = &http.Client{Transport: reach{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// API is the api connector's transport: its catalog is its description's operations, and each call one HTTP request
// to its API, which it makes from the description alone.
func API(ctx context.Context, req Request) (json.RawMessage, error) {
	spec, err := parseSpec(req.API)
	if err != nil || req.Kind != "api" || req.URL != spec.API.BaseURL {
		return nil, notSent(ErrUnavailable)
	}
	catalog, err := spec.catalog(req.API)
	if err != nil {
		return nil, notSent(ErrUnavailable)
	}
	if req.Action == "discover" {
		return json.Marshal(catalog)
	}
	op := spec.operation(req.Tool)
	if req.Action != "call" || req.Fingerprint != catalog.Fingerprint || op == nil {
		return nil, notSent(ErrChanged)
	}
	ctx, cancel := context.WithTimeout(ctx, apiCallTime)
	defer cancel()
	call, err := spec.request(ctx, op, req)
	if err != nil {
		return nil, notSent(err)
	}
	reply, err := apiHTTP.Do(call) // #nosec G704 -- the owner's described API, its address fixed, redirects refused
	if err != nil {
		return nil, ErrNoReply
	}
	defer func() { _ = reply.Body.Close() }()
	body, err := appdoor.ReadPacket(reply.Body)
	if err != nil {
		return nil, ErrNoReply
	}
	return answer(reply.StatusCode, body, spec.API.Omit)
}

// request is a call of op as its HTTP request: its arguments held to the tool's input schema, path parameters escaped
// into its path, query parameters into its query (an array's items each once), header parameters into headers of their
// own, and body parameters as one JSON object, each by its name on the wire. The description's headers go on it too.
func (s *apiSpec) request(ctx context.Context, op *apiOperation, req Request) (*http.Request, error) {
	args, err := op.arguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	path, err := op.fill(args, req.Values)
	if err != nil {
		return nil, err
	}
	query, header, body := []string{}, http.Header{}, map[string]any{}
	for _, p := range op.Params {
		value, ok := args[p.Name]
		if !ok {
			continue
		}
		switch p.In {
		case "query":
			items, isList := value.([]any)
			if !isList {
				items = []any{value}
			}
			for _, item := range items {
				text, ok := scalarText(item)
				if !ok {
					return nil, fmt.Errorf("query parameter %s takes strings, numbers and booleans", p.Name)
				}
				query = append(query, url.QueryEscape(p.wire())+"="+url.QueryEscape(text))
			}
		case "header":
			text, _ := scalarText(value)
			if strings.ContainsFunc(text, func(r rune) bool { return r < 32 && r != '\t' || r == 127 }) {
				return nil, fmt.Errorf("header parameter %s can't hold a control character", p.Name)
			}
			header.Set(p.wire(), text)
		case "body":
			place := body
			if p.Within != "" {
				inner, made := body[p.Within].(map[string]any)
				if !made {
					inner = map[string]any{}
					body[p.Within] = inner
				}
				place = inner
			}
			place[p.wire()] = value
		}
	}
	target := strings.TrimSuffix(s.API.BaseURL, "/") + path
	if len(query) > 0 {
		target += "?" + strings.Join(query, "&")
	}
	if len(target) > apiTargetMax {
		return nil, fmt.Errorf("the call's address is past %d KiB", apiTargetMax>>10)
	}
	var content io.Reader
	if op.Method != http.MethodGet && slices.ContainsFunc(op.Params, func(p apiParam) bool { return p.In == "body" }) {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(data)
	}
	call, err := http.NewRequestWithContext(ctx, op.Method, target, content)
	if err != nil {
		return nil, errors.New("the call's address is not one Skalet sends")
	}
	call.Header.Set("Accept", "application/json")
	for name := range s.API.Headers {
		if value := req.Headers[name]; !wellFormed(value) {
			return nil, fmt.Errorf("the header %s this API takes on every call is not one a header carries", name)
		}
		call.Header.Set(name, req.Headers[name])
	}
	maps.Copy(call.Header, header)
	if content != nil {
		call.Header.Set("Content-Type", "application/json")
	}
	if s.Auth != nil {
		if req.Bearer == "" || !wellFormed(req.Bearer) {
			return nil, errors.New("this connection isn't signed in")
		}
		if s.Auth.BasicUser != "" {
			call.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(s.Auth.BasicUser+":"+req.Bearer)))
		} else {
			call.Header.Set(s.Auth.header(), s.Auth.prefix()+req.Bearer)
		}
	}
	return call, nil
}

// arguments are a call's, held to its tool's input schema, with each parameter's default where the call gives none,
// and each encoded as the description says.
func (op *apiOperation) arguments(raw json.RawMessage) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	value, err := jsonschema.Decode(raw)
	if err != nil {
		return nil, errors.New("expected JSON object arguments")
	}
	source, err := json.Marshal(op.schema())
	if err != nil {
		return nil, err
	}
	decoded, err := jsonschema.Decode(source)
	if err != nil {
		return nil, err
	}
	schema, err := jsonschema.Compile(decoded)
	if err != nil {
		return nil, err
	}
	if err := schema.Validate(value); err != nil {
		return nil, fmt.Errorf("arguments: %w", err)
	}
	args, _ := value.(map[string]any)
	for _, p := range op.Params {
		if _, given := args[p.Name]; !given && p.Default != nil {
			args[p.Name] = p.Default
		}
		if v, given := args[p.Name]; given {
			args[p.Name] = p.encoded(v)
		}
	}
	return args, nil
}

// fill puts a path's parameters in its path, each escaped as one segment, or the owner's value of the input it names.
func (op *apiOperation) fill(args map[string]any, values map[string]string) (string, error) {
	var failed error
	path := placeholder.ReplaceAllStringFunc(op.Path, func(m string) string {
		name := m[1 : len(m)-1]
		text, ok := scalarText(args[name])
		if !slices.ContainsFunc(op.Params, func(p apiParam) bool { return p.Name == name && p.In == "path" }) {
			text, ok = values[name], values[name] != ""
		}
		if !ok || text == "" || text == "." || text == ".." {
			failed = fmt.Errorf("{%s} in the path needs a value that is a segment of its own", name)
		}
		return segment(text)
	})
	return path, failed
}

// pchars are the sub-delimiters a path segment holds as they are (RFC 3986, section 3.3), which url.PathEscape
// percent-encodes though the encoded form is another URI: ; and , stay encoded, which some servers read as a path's
// parameters.
var pchars = strings.NewReplacer("%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*")

// segment is a value as one path segment: / and every byte a segment can't hold percent-encoded.
func segment(text string) string { return pchars.Replace(url.PathEscape(text)) }

// scalarText is a string, number or boolean as a URL or header carries it.
func scalarText(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case bool:
		return strconv.FormatBool(v), true
	}
	return "", false
}

// answer is the API's answer as an MCP tool result: its text, without the fields the description omits when it is
// JSON, and as structuredContent too when it is a JSON object. Any status but 2xx is an error, its status first.
func answer(status int, body []byte, omit []string) (json.RawMessage, error) {
	good := status >= 200 && status < 300
	text := string(body)
	var structured map[string]any
	if value, err := jsonschema.Decode(body); err == nil {
		value = without(value, omit)
		compact, err := encode(value)
		if err != nil {
			return nil, ErrNoReply
		}
		text = string(compact)
		if object, ok := value.(map[string]any); ok && good {
			structured = object
		}
	}
	said := fmt.Sprintf("The API answered %d %s", status, http.StatusText(status))
	switch {
	case !good && text != "":
		text = said + ": " + text
	case text == "":
		text = said + " with nothing more."
	}
	result := map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": !good}
	if structured != nil {
		result["structuredContent"] = structured
	}
	data, err := encode(result)
	if err == nil && len(data) > appdoor.MaxPacket && structured != nil {
		delete(result, "structuredContent")
		data, err = encode(result)
	}
	if err != nil || len(data) > appdoor.MaxPacket {
		return nil, ErrNoReply
	}
	return data, nil
}

// without is a JSON value with the fields named in omit taken out, at any depth.
func without(value any, omit []string) any {
	switch v := value.(type) {
	case map[string]any:
		for key, field := range v {
			if slices.Contains(omit, key) {
				delete(v, key)
				continue
			}
			v[key] = without(field, omit)
		}
	case []any:
		for i := range v {
			v[i] = without(v[i], omit)
		}
	}
	return value
}

func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'}), nil
}
