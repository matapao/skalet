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

// /.well-known/skalet says what Skalet is, and nothing of an app's tools: they are Skalet's to call and to offer.
func TestTheWellKnownAnswerSaysWhatSkaletIsAndNothingOfTools(t *testing.T) {
	f := open(t, http.NotFoundHandler())
	code, body := get(t, f, "/.well-known/skalet", nil)
	var answer map[string]any
	if json.Unmarshal([]byte(body), &answer) != nil || code != http.StatusOK || answer["name"] != "skalet-test" ||
		len(answer) != 2 {
		t.Fatalf("%d %s", code, body)
	}
}

// No front passes a request to the app's tools on, however its path is written: only Skalet calls them.
func TestNoFrontPassesARequestToTheAppsToolsOn(t *testing.T) {
	reached := 0
	f := open(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached++ }))
	for _, path := range []string{"/.tools", "/.tools/add_note", "//.tools/add_note", "/a/../.tools/add_note",
		"/.tools/../.tools/x", "/%2Etools/add_note"} {
		if code, _ := get(t, f, path, nil); code != http.StatusNotFound && code != http.StatusBadRequest {
			t.Errorf("%s: %d, not refused", path, code)
		}
	}
	if reached != 0 {
		t.Fatalf("the app's service was reached %d times", reached)
	}
	if code, _ := get(t, f, "/.toolshed", nil); code != http.StatusOK || reached != 1 {
		t.Fatalf("a path beside the tools': %d, reached %d", code, reached)
	}
}

// Who calls a tool is Skalet's to say: a client's x-skalet-origin never reaches the app.
func TestAClientsOriginHeaderNeverReachesTheApp(t *testing.T) {
	var seen []string
	f := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Values("x-skalet-origin")
	}))
	if code, _ := get(t, f, "/notes", map[string]string{"x-skalet-origin": "owner-agent"}); code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	if len(seen) != 0 {
		t.Fatalf("the app saw x-skalet-origin %v", seen)
	}
}
