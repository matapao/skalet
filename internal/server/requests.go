package server

import (
	"encoding/json"
	"net/http"

	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// The bounds of requests whose fields are few and short, beside those with limits of their own.
const (
	// shortRequest bounds a request of a few short fields, an id, a revision, a choice: well within 1 KiB.
	shortRequest = 1 << 10
	// clientRequest bounds the owner's own client at a provider: its id, secret and the host it sends the browser
	// back to, each within the hundreds of bytes providers give.
	clientRequest = 4 << 10
	// bearerRequest bounds a new bearer token for a connection: the token, 4 KiB at most as the gateway takes it, with
	// its revision.
	bearerRequest = 8 << 10
	// connectionRulesMax bounds an app's rules for a connection's tools at once: a rule for each of its 128 tools at
	// most (gateway's toolsMax), a name of 64 characters and the rule each.
	connectionRulesMax = 16 << 10
)

// readRequest reads a JSON request of at most max bytes into into, held to its schema; false, answered, when it isn't
// one.
func readRequest(w http.ResponseWriter, r *http.Request, schema string, max int64, into any) bool {
	data, err := web.ReadJSON(r, max)
	if err != nil {
		web.ReplyError(w, err)
		return false
	}
	if _, err := schemas.Parse(schema, data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return false
	}
	if json.Unmarshal(data, into) != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid request."))
		return false
	}
	return true
}
