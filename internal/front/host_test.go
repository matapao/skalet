package front

import (
	"context"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"

	"skalet.app/skalet/internal/owner"
)

// A page removing one of its folders changes state: an owner front passes the request on to Skalet from the app's own
// origin only, never from another's, an opaque origin's or another site's included.
func TestAnOwnerFrontTakesAFoldersRemovalFromItsOwnOriginOnly(t *testing.T) {
	token, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := owner.NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	var reached atomic.Int32
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	f, err := Open(context.Background(), "test", "main", "owner", Owner, 0, folder(t, map[string]string{"index.html": "the app"}),
		Options{Name: func() string { return "skalet-test" }, Owner: gate, BrowserAPI: api})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close(context.Background()) })
	own := "http://127.0.0.1:" + strconv.Itoa(f.Port)
	for _, from := range []map[string]string{{"Origin": "http://127.0.0.1:1"}, {"Origin": "null"}, {"Sec-Fetch-Site": "same-site"}, {"Origin": own}} {
		from[owner.Header] = token
		code, _ := do(t, f, http.MethodDelete, "/.skalet/host/session?folder=report%3A7", from)
		if want := map[bool]int{true: http.StatusNoContent, false: http.StatusForbidden}[from["Origin"] == own]; code != want {
			t.Errorf("from %v: %d", from, code)
		}
	}
	if reached.Load() != 1 {
		t.Fatal("a removal from another origin reached Skalet", reached.Load())
	}
}
