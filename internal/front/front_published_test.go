package front

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"
)

// noteFormat is the test app's one payload format, a JSON Schema.
const noteFormat = `{"type":"object","properties":{"text":{"type":"string","maxLength":2000}},"required":["text"]}`

// A front serves its app's payload formats as JSON, same-origin, cacheable while their bytes stay the same, and
// nothing else under their path.
func TestAFrontServesItsAppsPayloadFormats(t *testing.T) {
	f := open(t, http.NotFoundHandler())
	base := "http://127.0.0.1:" + strconv.Itoa(f.Port)
	request := func(path, etag string) (int, http.Header, string) {
		r, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if etag != "" {
			r.Header.Set("if-none-match", etag)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, response.Header, string(body)
	}
	code, header, body := request("/.skalet/spaces/formats/note.json", "")
	if code != http.StatusOK || body != noteFormat {
		t.Fatalf("%d %s", code, body)
	}
	if header.Get("content-type") != "application/json" || header.Get("access-control-allow-origin") != "" {
		t.Fatalf("headers %v", header)
	}
	etag := header.Get("etag")
	if etag == "" {
		t.Fatal("no etag")
	}
	if again, _, _ := request("/.skalet/spaces/formats/note.json", etag); again != http.StatusNotModified {
		t.Fatalf("the same bytes again: %d", again)
	}
	for _, path := range []string{"/.skalet/spaces/formats/other.json", "/.skalet/spaces/formats/note",
		"/.skalet/spaces/formats/Note.json", "/.skalet/spaces/formats/../note.json", "/.skalet/spaces/formats/"} {
		if code, _ := get(t, f, path, nil); code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, code)
		}
	}
}

// /.well-known/skalet says where the app's own MCP server is, on the front of the listener it is on, by the host the
// request named; a front of another listener says nothing of it.
func TestTheWellKnownAnswerNamesTheAppsMCPOnItsOwnListener(t *testing.T) {
	f := open(t, http.NotFoundHandler())
	code, body := get(t, f, "/.well-known/skalet", nil)
	var answer struct{ Skalet, Name, MCP string }
	if json.Unmarshal([]byte(body), &answer) != nil || code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if want := "http://127.0.0.1:" + strconv.Itoa(f.Port) + "/mcp"; answer.MCP != want || answer.Name != "skalet-test" {
		t.Fatalf("%+v, want mcp %s", answer, want)
	}
	other, err := Open(context.Background(), "test", "pages", "owner", 0, &service{}, Options{
		Name: func() string { return "skalet-test" }, Hosts: func() []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close(context.Background()) })
	var elsewhere map[string]any
	if _, body := get(t, other, "/.well-known/skalet", nil); json.Unmarshal([]byte(body), &elsewhere) != nil ||
		elsewhere["mcp"] != nil || elsewhere["name"] != "skalet-test" {
		t.Fatalf("another listener's front: %s", body)
	}
}
