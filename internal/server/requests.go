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
