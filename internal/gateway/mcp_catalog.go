package gateway

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// catalog lists what the server offers, and signs it: its tools always, unless it declared capabilities without
// them; its prompts, and its resource templates, when it declares them; its resources too when withResources, which
// are outside the fingerprint. Every definition is the provider's whole, unknown fields too.
func (s *mcpSession) catalog(ctx context.Context, instructions string, withResources bool) (Catalog, error) {
	budget := definitionsMax - len(instructions)
	tools, prompts, templates := []map[string]any{}, []map[string]any{}, []map[string]any{}
	if s.caps == nil || offered(s.caps.Tools) {
		listed, err := s.list(ctx, "tools/list", "tools", toolsMax, &budget)
		if err != nil {
			return Catalog{}, err
		}
		names := map[string]bool{}
		s.params = map[string][]headerParam{}
		for _, t := range listed {
			name, ok := t["name"].(string)
			if !ok || !validTool.MatchString(name) || names[name] {
				return Catalog{}, ErrUnavailable
			}
			names[name] = true
			if s.modern {
				params, ok := headerParams(t["inputSchema"])
				if !ok {
					continue // MCP leaves out a tool whose header parameters it can't take
				}
				s.params[name] = params
			}
			if t["description"] == nil {
				t["description"] = ""
			}
			tools = append(tools, t)
		}
	}
	if s.caps != nil && offered(s.caps.Prompts) {
		listed, err := s.list(ctx, "prompts/list", "prompts", promptsMax, &budget)
		if err != nil {
			return Catalog{}, err
		}
		names := map[string]bool{}
		for _, p := range listed {
			name, ok := p["name"].(string)
			if !ok || names[name] {
				return Catalog{}, ErrUnavailable
			}
			names[name] = true
			if validTool.MatchString(name) {
				prompts = append(prompts, p) // one whose name Skalet can't pass on as it is stays out
			}
		}
	}
	readable := s.caps != nil && offered(s.caps.Resources)
	if readable {
		listed, err := s.list(ctx, "resources/templates/list", "resourceTemplates", templatesMax, &budget)
		if e, ok := errors.AsType[*RPCError](err); ok && e.Code == -32601 {
			listed, err = nil, nil // a server with resources but no templates may not have the method
		}
		if err != nil {
			return Catalog{}, err
		}
		templates = listed
	}
	slices.SortFunc(tools, func(a, b map[string]any) int { return strings.Compare(text(a, "name"), text(b, "name")) })
	slices.SortFunc(prompts, func(a, b map[string]any) int { return strings.Compare(text(a, "name"), text(b, "name")) })
	slices.SortFunc(templates, func(a, b map[string]any) int {
		return cmp.Or(strings.Compare(text(a, "uriTemplate"), text(b, "uriTemplate")), strings.Compare(text(a, "name"), text(b, "name")))
	})
	// Include the entire provider definition in the approval, including unknown fields. A server with neither
	// instructions, prompts nor templates is signed as before they were.
	var signed any = tools
	if instructions != "" || len(prompts)+len(templates) > 0 {
		whole := map[string]any{"tools": tools}
		if instructions != "" {
			whole["instructions"] = instructions
		}
		if len(prompts) > 0 {
			whole["prompts"] = prompts
		}
		if len(templates) > 0 {
			whole["resourceTemplates"] = templates
		}
		signed = whole
	}
	var canonical bytes.Buffer
	enc := json.NewEncoder(&canonical)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(signed); err != nil {
		return Catalog{}, err
	}
	c := Catalog{Instructions: instructions, Readable: readable, Fingerprint: fmt.Sprintf("%x", sha256.Sum256(bytes.TrimSuffix(canonical.Bytes(), []byte{'\n'})))}
	b, err := json.Marshal(tools)
	if err != nil || json.Unmarshal(b, &c.Tools) != nil {
		return Catalog{}, ErrUnavailable
	}
	if c.Prompts, err = raws(prompts); err != nil {
		return Catalog{}, err
	}
	if c.Templates, err = raws(templates); err != nil {
		return Catalog{}, err
	}
	if readable && withResources {
		left := resourcesBytes
		listed, err := s.list(ctx, "resources/list", "resources", resourcesMax, &left)
		if err != nil {
			return Catalog{}, err
		}
		if c.Resources, err = raws(listed); err != nil {
			return Catalog{}, err
		}
	}
	if !c.valid() {
		return Catalog{}, ErrUnavailable
	}
	return c, nil
}

// list reads a listing to its end (tools/list and the like): the items under key of each of its pages, within max of
// them and what is left of budget, its bytes, and pagesMax pages.
func (s *mcpSession) list(ctx context.Context, method, key string, maxItems int, budget *int) ([]map[string]any, error) {
	items := []map[string]any{}
	seen := map[string]bool{}
	var params map[string]any
	for range pagesMax {
		raw, err := s.rpc(ctx, method, params, false, "", nil)
		if err != nil {
			return nil, err
		}
		if *budget -= len(raw); *budget < 0 {
			return nil, ErrUnavailable
		}
		var page map[string]json.RawMessage
		var listed []map[string]any
		var cursor *string
		if json.Unmarshal(raw, &page) != nil {
			return nil, ErrUnavailable
		}
		decoder := json.NewDecoder(bytes.NewReader(page[key]))
		decoder.UseNumber()
		if decoder.Decode(&listed) != nil || listed == nil || len(items)+len(listed) > maxItems || slices.ContainsFunc(listed, func(item map[string]any) bool { return item == nil }) ||
			len(page["nextCursor"]) > 0 && json.Unmarshal(page["nextCursor"], &cursor) != nil {
			return nil, ErrUnavailable
		}
		items = append(items, listed...)
		if cursor == nil || *cursor == "" {
			return items, nil
		}
		if seen[*cursor] {
			return nil, ErrUnavailable
		}
		seen[*cursor] = true
		params = map[string]any{"cursor": *cursor}
	}
	return nil, ErrUnavailable
}

// text is a definition's string field, or "".
func text(definition map[string]any, key string) string {
	value, _ := definition[key].(string)
	return value
}

// raws are definitions each as JSON.
func raws(definitions []map[string]any) ([]json.RawMessage, error) {
	if len(definitions) == 0 {
		return nil, nil
	}
	out := make([]json.RawMessage, 0, len(definitions))
	for _, d := range definitions {
		b, err := json.Marshal(d)
		if err != nil {
			return nil, ErrUnavailable
		}
		out = append(out, b)
	}
	return out, nil
}
