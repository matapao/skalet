package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
)

// The bounds of a connection's catalog, which the owner reviews and Skalet keeps sealed with each connection.
const (
	// toolsMax bounds a catalog's tools: the owner reviews each, and every one that is on is offered to a runtime.
	toolsMax = 128
	// promptsMax and templatesMax bound an MCP server's prompts and resource templates, reviewed as its tools are.
	promptsMax   = 128
	templatesMax = 128
	// definitionsMax bounds what a catalog's definitions take as listed: its instructions, tools, prompts and
	// templates, a few KiB each.
	definitionsMax = 256 << 10
	// resourcesMax and resourcesBytes bound one listing of an MCP server's resources, which change on their own: a few
	// hundred is what a person scans, and a server with more names the rest by its templates.
	resourcesMax   = 512
	resourcesBytes = 256 << 10
	// catalogMax bounds a catalog as discovery gives it: its definitions and the resources it listed then.
	catalogMax = definitionsMax + resourcesBytes
	// pagesMax bounds the pages of one listing: a server that pages further is paging in circles.
	pagesMax = 128
	// uriMax bounds a resource's address or template: long data addresses are read, not named.
	uriMax = 8 << 10
)

// Catalog is what a connection offers: an api connector's operations as tools, or an MCP server's tools, prompts and
// resources, each prompt, template and resource its provider's definition whole. The fingerprint covers the
// instructions, tools, prompts and templates; the resources listed at discovery change on their own, so they are
// outside it, and listed again when asked for (Store.Resources).
type Catalog struct {
	Instructions string            `json:"instructions,omitempty"`
	Tools        []Tool            `json:"tools"`
	Prompts      []json.RawMessage `json:"prompts,omitempty"`
	Templates    []json.RawMessage `json:"resourceTemplates,omitempty"`
	Resources    []json.RawMessage `json:"resources,omitempty"`
	// Readable is whether the server offers resources to read, though it may list none yet.
	Readable    bool   `json:"readable,omitempty"`
	Fingerprint string `json:"fingerprint"`
}

// ConnectionResources begins the address Skalet gives a connection's resource or template, in skalet mcp and in a
// turn's graph alike: Skalet's own scheme, as its skills' (skalet://skills/, skalet://apps/), then the connection's id,
// which tells two connections' same addresses apart, then the address its server gave, as it is, so cutting the prefix
// gives it back whole and a template keeps its expressions. skalet://connections/<id> alone is the whole connection.
const ConnectionResources = "skalet://connections/"

// Listing is an MCP connection's resources as its server lists them now, with its resource templates.
type Listing struct {
	Resources []json.RawMessage `json:"resources"`
	Templates []json.RawMessage `json:"resourceTemplates"`
}

// readCatalog is a discovery's catalog, held to what a catalog may be.
func readCatalog(raw json.RawMessage) (Catalog, error) {
	var c Catalog
	if len(raw) > catalogMax || json.Unmarshal(raw, &c) != nil || !c.valid() {
		return Catalog{}, errors.New("invalid tool catalog")
	}
	return c, nil
}

func (c Catalog) valid() bool {
	if !fingerprint.MatchString(c.Fingerprint) || len(c.Tools) > toolsMax || len(c.Prompts) > promptsMax ||
		len(c.Templates) > templatesMax || len(c.Resources) > resourcesMax || !c.Readable && len(c.Templates)+len(c.Resources) > 0 {
		return false
	}
	seen := map[string]bool{}
	for _, t := range c.Tools {
		var schema map[string]any
		if !validTool.MatchString(t.Name) || seen[t.Name] || json.Unmarshal(t.Input, &schema) != nil || schema == nil {
			return false
		}
		seen[t.Name] = true
	}
	prompts := map[string]bool{}
	for _, p := range c.Prompts {
		name := named(p, "name")
		if !validTool.MatchString(name) || prompts[name] {
			return false
		}
		prompts[name] = true
	}
	for _, t := range c.Templates {
		if !resourceTemplate(t) {
			return false
		}
	}
	for _, r := range c.Resources {
		if !listedResource(r) {
			return false
		}
	}
	return true
}

// Prompt is the connection's prompt by its name, as its provider defined it.
func (c Catalog) Prompt(name string) (json.RawMessage, bool) {
	for _, p := range c.Prompts {
		if named(p, "name") == name {
			return p, true
		}
	}
	return nil, false
}

// named is a definition's string field, or "" when it has none.
func named(raw json.RawMessage, key string) string {
	var fields map[string]json.RawMessage
	var value string
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields[key], &value) != nil {
		return ""
	}
	return value
}

// resourceTemplate is whether raw is a resource template: an object with a name and an address template.
func resourceTemplate(raw json.RawMessage) bool {
	var t struct {
		Name        *string `json:"name"`
		URITemplate string  `json:"uriTemplate"`
	}
	return json.Unmarshal(raw, &t) == nil && t.Name != nil && t.URITemplate != "" && len(t.URITemplate) <= uriMax
}

// listedResource is whether raw is a resource: an object with a name and an address.
func listedResource(raw json.RawMessage) bool {
	var r struct {
		Name *string `json:"name"`
		URI  string  `json:"uri"`
	}
	return json.Unmarshal(raw, &r) == nil && r.Name != nil && resourceAddress(r.URI)
}

// resourceAddress is whether uri is a resource's address as Skalet passes it on: an absolute URI, within uriMax.
func resourceAddress(uri string) bool {
	if len(uri) > uriMax || bytes.ContainsAny([]byte(uri), "\x00\r\n") {
		return false
	}
	if u, err := url.Parse(uri); err == nil {
		return u.Scheme != ""
	}
	return false
}
