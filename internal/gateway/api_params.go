package gateway

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// headerToken is a header's name as HTTP has it (RFC 9110, section 5.6.2).
var headerToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// apiParam is one of an operation's parameters: its name in the tool's input, and where and as what it goes to the API.
type apiParam struct {
	Name string `json:"name"`
	// APIName is its name on the wire (a query key, header or body key) when that isn't its name in the tool's input.
	APIName string `json:"apiName"`
	In      string `json:"in"`
	// Within is the top-level body object a body parameter goes inside, made when absent.
	Within string `json:"within"`
	Type   string `json:"type"`
	// Encoding is how a string goes, as its UTF-8 bytes: base64, or base64url unpadded; Prefix goes before the text.
	Encoding    string `json:"encoding"`
	Prefix      string `json:"prefix"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	Enum        []any  `json:"enum"`
	Default     any    `json:"default"`
}

// wire is a parameter's name as the API takes it.
func (p *apiParam) wire() string {
	if p.APIName != "" {
		return p.APIName
	}
	return p.Name
}

// slot is where a parameter goes, which no other of its operation's takes: its place, its object and its name there,
// a header's whatever its case.
func (p *apiParam) slot() string {
	name := p.wire()
	if p.In == "header" {
		name = http.CanonicalHeaderKey(name)
	}
	return p.In + "\x00" + p.Within + "\x00" + name
}

// encoded is a parameter's value as it goes: a string the description encodes, its UTF-8 bytes in base64 or base64url
// (unpadded, RFC 4648 section 5) after its prefix, and any other value as it is.
func (p *apiParam) encoded(value any) any {
	text, ok := value.(string)
	switch {
	case !ok:
		return value
	case p.Encoding == "base64":
		return p.Prefix + base64.StdEncoding.EncodeToString([]byte(text))
	case p.Encoding == "base64url":
		return p.Prefix + base64.RawURLEncoding.EncodeToString([]byte(text))
	}
	return value
}

func (s *apiSpec) checkOperation(op *apiOperation) error {
	params := map[string]*apiParam{}
	slots := map[string]bool{}
	objects := map[string]bool{}
	for i := range op.Params {
		p := &op.Params[i]
		if params[p.Name] != nil {
			return fmt.Errorf("two parameters are named %s", p.Name)
		}
		params[p.Name] = p
		if err := s.checkParam(op, p); err != nil {
			return err
		}
		if slots[p.slot()] {
			return fmt.Errorf("two %s parameters go to the API as %s", p.In, p.wire())
		}
		slots[p.slot()] = true
		if p.Within != "" {
			objects[p.Within] = true
		}
	}
	for _, p := range op.Params {
		if p.In == "body" && p.Within == "" && objects[p.wire()] {
			return fmt.Errorf("body parameter %s goes to the API as %s, the object others go inside", p.Name, p.wire())
		}
	}
	for _, m := range placeholder.FindAllStringSubmatch(op.Path, -1) {
		if p := params[m[1]]; p != nil && p.In == "path" {
			continue
		}
		if in := s.input(m[1]); in == nil || in.Secret {
			return fmt.Errorf("{%s} in its path is a path parameter, or an input that isn't secret", m[1])
		}
	}
	if strings.ContainsAny(placeholder.ReplaceAllString(op.Path, ""), "{}") {
		return errors.New("its path has a brace outside a {name}")
	}
	return nil
}

func (s *apiSpec) checkParam(op *apiOperation, p *apiParam) error {
	scalar := p.Type != "array" && p.Type != "object"
	_, everyCall := s.API.header(p.wire())
	switch {
	case p.In == "path" && (!scalar || !strings.Contains(op.Path, "{"+p.Name+"}")):
		return fmt.Errorf("path parameter %s is a string, number or boolean in its path", p.Name)
	case p.In == "path" && !p.Required && p.Default == nil:
		return fmt.Errorf("path parameter %s is required or has a default", p.Name)
	case p.In == "path" && p.APIName != "":
		return fmt.Errorf("path parameter %s is named in its path, not by apiName", p.Name)
	case p.In == "query" && p.Type == "object":
		return fmt.Errorf("query parameter %s is no object", p.Name)
	case p.In == "header" && (!scalar || !headerToken.MatchString(p.wire()) || reservedHeader(p.wire(), s.Auth)):
		return fmt.Errorf("header parameter %s is a string, number or boolean, in a header no credential, cookie or connection uses", p.Name)
	case p.In == "header" && everyCall:
		return fmt.Errorf("header parameter %s goes in %s, which api.headers sends on every call", p.Name, p.wire())
	case p.In == "body" && op.Method == http.MethodGet:
		return fmt.Errorf("a GET has no body for %s", p.Name)
	case p.Within != "" && p.In != "body":
		return fmt.Errorf("parameter %s: only a body parameter goes within an object", p.Name)
	case p.Encoding != "" && p.Type != "string":
		return fmt.Errorf("parameter %s: only a string is encoded", p.Name)
	case p.Prefix != "" && p.Encoding == "":
		return fmt.Errorf("parameter %s: a prefix goes before an encoding", p.Name)
	}
	return p.checkValues()
}

// checkValues holds a parameter's enum and default to its type, as the tool's input schema says.
func (p *apiParam) checkValues() error {
	values := slices.Clone(p.Enum)
	if p.Default != nil {
		values = append(values, p.Default)
	}
	for _, v := range values {
		if !fits(p.Type, v) {
			return fmt.Errorf("parameter %s: its enum and default are its type", p.Name)
		}
	}
	return nil
}

// fits reports whether a value decoded with json.Number is of a parameter's type.
func fits(kind string, v any) bool {
	switch v := v.(type) {
	case string:
		return kind == "string"
	case bool:
		return kind == "boolean"
	case json.Number:
		_, err := v.Int64()
		return kind == "number" || kind == "integer" && err == nil
	case []any:
		return kind == "array"
	case map[string]any:
		return kind == "object"
	}
	return false
}

// header is the api.headers template of a header, whatever the case of its name.
func (t *apiTarget) header(name string) (string, bool) {
	for key, template := range t.Headers {
		if http.CanonicalHeaderKey(key) == http.CanonicalHeaderKey(name) {
			return template, true
		}
	}
	return "", false
}

// checkHeaders holds api.headers to what a call may send: each header once, none a credential, cookie or the
// connection travels in, nor the auth's own, and each template's inputs ones the description has.
func (s *apiSpec) checkHeaders() error {
	seen := map[string]bool{}
	for name, template := range s.API.Headers {
		canonical := http.CanonicalHeaderKey(name)
		if seen[canonical] || reservedHeader(name, s.Auth) {
			return fmt.Errorf("api.headers can't send %s", name)
		}
		seen[canonical] = true
		for _, m := range placeholder.FindAllStringSubmatch(template, -1) {
			if s.input(m[1]) == nil {
				return fmt.Errorf("api.headers: {%s} names no input", m[1])
			}
		}
	}
	return nil
}

// headers are api.headers as a call sends them, filled from the owner's inputs, secret ones too: credentials, which
// go to the API's own address alone.
func (s *apiSpec) headers(inputs map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for name, template := range s.API.Headers {
		value, err := s.expand(template, inputs)
		if err != nil {
			return nil, err
		}
		out[name] = value
	}
	return out, nil
}
