// Package discovery answers GET /.well-known/skalet: what this Skalet is, by its version and name, and on an app's
// front the address of the app's own MCP server there, when it has one (schemas/discovery.schema.json). The npm
// package skalet's findSkalet() reads it. It sends no CORS headers: until we know which origins must read it, only
// same-origin pages and programs do.
package discovery

import (
	"net/http"

	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// Answer is the discovery answer.
type Answer struct {
	Skalet string `json:"skalet"`
	Name   string `json:"name"`
	// MCP is the app's own MCP server on the front that answers, where an agent connects to it: never Skalet's.
	MCP string `json:"mcp,omitempty"`
}

// Path is where every Skalet listener answers.
const Path = "/.well-known/skalet"

// Handler answers with this Skalet's version and its name now.
func Handler(name func() string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { Reply(w, name(), "") }
}

// Reply answers with this Skalet's version, its name, and an app's MCP server's address on this front ("" for none).
func Reply(w http.ResponseWriter, name, mcp string) {
	web.Reply(w, http.StatusOK, Answer{Skalet: version.Version, Name: name, MCP: mcp})
}
