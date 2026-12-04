// Package discovery answers GET /.well-known/skalet: what this Skalet is, by its version and name
// (schemas/discovery.schema.json), for a page to learn that a Skalet serves it, and which. It sends no CORS headers:
// until we know which origins must read it, only same-origin pages and programs do.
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
}

// Path is where every Skalet listener answers.
const Path = "/.well-known/skalet"

// Handler answers with this Skalet's version and its name now.
func Handler(name func() string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { Reply(w, name()) }
}

// Reply answers with this Skalet's version and its name.
func Reply(w http.ResponseWriter, name string) {
	web.Reply(w, http.StatusOK, Answer{Skalet: version.Version, Name: name})
}
