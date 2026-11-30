package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// The sidebar's requests in words go to Skalet's engine, which runs them on the runtime the owner picked, through
// The core. The launcher starts the engine when one comes, passes the turn's events on as they come, adds an `open`
// event when the run opens an app (through the owner tools), and keeps the request and its reply in Skalet's thread.

// sse is one server-sent event as it came, with its name and its data.
type sse struct {
	raw  []byte
	name string
	data []byte
}

// readEvents reads server-sent events until the stream ends, or until ctx does: its reader has gone, and an event
// that waits for it never will be taken.
func readEvents(ctx context.Context, body io.Reader, events chan<- sse) {
	defer close(events)
	reader := bufio.NewReaderSize(body, 64<<10)
	var event sse
	var raw bytes.Buffer
	for {
		line, err := reader.ReadBytes('\n')
		raw.Write(line)
		text := strings.TrimRight(string(line), "\r\n")
		switch {
		case text == "" && raw.Len() > len(line):
			event.raw = append([]byte{}, raw.Bytes()...)
			select {
			case events <- event:
			case <-ctx.Done():
				return
			}
			event, raw = sse{}, bytes.Buffer{}
		case text == "":
			raw.Reset()
		case strings.HasPrefix(text, "event:"):
			event.name = strings.TrimSpace(strings.TrimPrefix(text, "event:"))
		case strings.HasPrefix(text, "data:"):
			event.data = append(event.data, strings.TrimSpace(strings.TrimPrefix(text, "data:"))...)
		}
		if err != nil {
			return
		}
	}
}

func writeEvent(w io.Writer, name string, value any) {
	data, _ := json.Marshal(value)
	_, _ = io.WriteString(w, "event: "+name+"\ndata: "+string(data)+"\n\n")
}

// engineRequest sends a request to the engine's backend, starting the engine first.
func (s *Server) engineRequest(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	a, err := s.Apps.Get(engine.ID)
	if err != nil {
		return nil, web.Fail(http.StatusServiceUnavailable, "Skalet's engine isn't installed.")
	}
	address, token, err := a.Backend(ctx, "main")
	if err != nil {
		return nil, err
	}
	// #nosec G704 -- the engine's backend, on loopback at the port Skalet gave it
	request, err := http.NewRequestWithContext(ctx, method, "http://"+address+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("x-skalet-proxy", token)
	if body != nil {
		request.Header.Set("content-type", "application/json")
	}
	return engineClient.Do(request) // #nosec G704 -- as above
}

// engineClient carries the engine's proxy token, so it never follows a redirect: Go's own client keeps a custom header
// such as x-skalet-proxy on the next request, wherever the redirect sends it.
var engineClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// assistantRuntimes are the runtimes as the engine sees them, with the models and efforts each offers.
func (s *Server) assistantRuntimes(w http.ResponseWriter, r *http.Request) {
	response, err := s.engineRequest(r.Context(), http.MethodGet, "/runtimes", nil)
	if err != nil {
		web.Reply(w, http.StatusOK, map[string]any{"runtimes": []any{}, "problem": err.Error()})
		return
	}
	defer func() { _ = response.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	var list struct {
		Runtimes []json.RawMessage `json:"runtimes"`
	}
	if response.StatusCode != http.StatusOK || json.Unmarshal(data, &list) != nil {
		web.Reply(w, http.StatusOK, map[string]any{"runtimes": []any{}, "problem": "Skalet's engine didn't answer as it should."})
		return
	}
	web.Reply(w, http.StatusOK, map[string]any{"runtimes": list.Runtimes})
}

func newTurn() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// assistantTurn runs the owner's request on the engine, and passes its events on.
func (s *Server) assistantTurn(w http.ResponseWriter, r *http.Request) {
	data, err := web.ReadJSON(r, 32<<10)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("assistant-turn", data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return
	}
	body := map[string]string{}
	if err := json.Unmarshal(data, &body); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid request."))
		return
	}
	body["prompt"] = strings.TrimSpace(body["prompt"])
	turn := newTurn()
	body["turn"] = turn
	forward, _ := json.Marshal(body)
	opened := s.owner.watch(turn)
	defer s.owner.release(turn)
	response, err := s.engineRequest(r.Context(), http.MethodPost, "/turns", forward)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		failure, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		web.ReplyError(w, web.Fail(response.StatusCode, "Skalet's engine refused the request: "+strings.TrimSpace(string(failure))))
		return
	}
	s.Activity.Note("skalet", "Skalet", "you", body["prompt"])
	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("cache-control", "no-store")
	flush := func() {
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}
	writeEvent(w, "turn", map[string]string{"turn": turn})
	flush()
	events := make(chan sse, 16)
	reading, stop := context.WithCancel(r.Context())
	defer stop() // whatever ends the turn here, the reader ends too
	go readEvents(reading, response.Body, events)
	for {
		select {
		case event, ok := <-events:
			if !ok {
				return
			}
			// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- server-sent events, text/event-stream with nosniff, never HTML
			_, _ = w.Write(event.raw)
			flush()
			if event.name == "done" {
				s.Activity.Note("skalet", "Skalet", "reply", replyOf(event.data))
				return
			}
		case url := <-opened:
			writeEvent(w, "open", map[string]string{"url": url})
			flush()
		case <-r.Context().Done():
			return
		}
	}
}

// replyOf is what Skalet's thread keeps of a turn's end: its reply, or why there is none.
func replyOf(data []byte) string {
	var done struct {
		OK        bool   `json:"ok"`
		Text      string `json:"text"`
		Error     string `json:"error"`
		Cancelled bool   `json:"cancelled"`
	}
	_ = json.Unmarshal(data, &done)
	switch {
	case done.Cancelled:
		return "Stopped."
	case done.OK && done.Text != "":
		return done.Text
	case done.Error != "":
		return "That didn't finish: " + done.Error
	}
	return "That didn't finish."
}

// assistantCancel stops a turn under way.
func (s *Server) assistantCancel(w http.ResponseWriter, r *http.Request) {
	turn := r.PathValue("turn")
	if len(turn) != 16 || strings.Trim(turn, "0123456789abcdef") != "" {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "No such turn."))
		return
	}
	response, err := s.engineRequest(r.Context(), http.MethodDelete, "/turns/"+turn, nil)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	_ = response.Body.Close()
	w.WriteHeader(response.StatusCode)
}
