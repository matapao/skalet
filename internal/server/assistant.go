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

	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/toolgraph"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// The sidebar's requests in words go to Skalet's engine, which runs them on the runtime the owner picked, through the
// task runner (internal/tasksandbox). The launcher passes the turn's events on as they come, adds an `open` event when
// the run opens an app (through the owner tools), and keeps the request and its reply in Skalet's thread.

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

const taskIsolationRequired = "Native agent tasks need a private filesystem and process tree. This service has no isolated task runner."

// isolationProblem is why this Skalet has no task runner, as the runner's check of its isolation said, or "" when it
// has one.
func (s *Server) isolationProblem() string {
	switch {
	case s.taskRunner != nil:
		return ""
	case s.taskCheck != nil && s.taskCheck.Problem != "":
		return s.taskCheck.Backend + " could not verify task isolation. " + s.taskCheck.Problem
	}
	return taskIsolationRequired
}

// taskRuntimeProblem is why no turn runs here, or "" when one does: in the task runner, or a test's stand-in for it.
func (s *Server) taskRuntimeProblem() string {
	if s.o.executeTask != nil {
		return ""
	}
	return s.isolationProblem()
}

// engineRequest dispatches a turn to the in-process Go engine.
func (s *Server) engineRequest(ctx context.Context, method, path string, body []byte, headers http.Header) (*http.Response, error) {
	if problem := s.taskRuntimeProblem(); problem != "" {
		return nil, web.Fail(http.StatusServiceUnavailable, problem)
	}
	if s.o.executeTask != nil {
		return s.o.executeTask(s, ctx, method, path, body, headers)
	}
	return s.nativeEngineRequest(ctx, method, path, body, headers)
}

// assistantRuntimes are the runtimes as the engine sees them, with the models and efforts each offers.
func (s *Server) assistantRuntimes(w http.ResponseWriter, r *http.Request) {
	response, err := s.engineRequest(r.Context(), http.MethodGet, "/runtimes", nil, nil)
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
	s.sessionTurn(w, r, "")
}

// The tool grant stays in the gateway. Only run input travels on to the engine. Instructions are an app's own text
// for its turn; Skalet's own turns carry none.
type engineTurn struct {
	Runtime      string   `json:"runtime"`
	Prompt       string   `json:"prompt"`
	Instructions []string `json:"instructions,omitempty"`
	Session      string   `json:"session,omitempty"`
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	Turn         string   `json:"turn"`
	// Folder is the app's name for where the turn works: its sessions resume there, and its held calls and grants are
	// keyed by it. none is a turn with no folder of its own: a new scratch folder, removed after, no tools, no resuming.
	Folder string `json:"folder,omitempty"`
	// Files are files of the turn's named folder its app's page gives it, told on a session's first turn (turnFiles).
	Files []tasksandbox.File `json:"files,omitempty"`
}

// turnBodyBytes is a turn request's whole body: its prompt, an app's instructions and its files at their limits
// (tasksandbox.MaxPromptBytes, MaxInstructionsBytes and the files'), every byte escaped as JSON may write it (\u0000 is
// six), and room for its other fields.
const turnBodyBytes = 6*(tasksandbox.MaxPromptBytes+tasksandbox.MaxInstructionsBytes) + turnFunctionsBytes + toolgraph.MaxBytes +
	6*tasksandbox.MaxFiles*(tasksandbox.MaxFilePathBytes+tasksandbox.MaxFileNameBytes+tasksandbox.MaxFileTypeBytes) + 8<<10

func (s *Server) sessionTurn(w http.ResponseWriter, r *http.Request, app string) {
	data, err := web.ReadJSON(r, turnBodyBytes)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("assistant-turn", data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return
	}
	var body struct {
		engineTurn
		Tools     []json.RawMessage `json:"tools"`
		Functions []json.RawMessage `json:"functions"`
		Graph     json.RawMessage   `json:"graph"`
		// SkipUnavailable grants the tools there now and names the rest on the turn's first event, where a tool that
		// isn't there would refuse the turn.
		SkipUnavailable bool `json:"skipUnavailable"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid request."))
		return
	}
	// Skalet adds nothing to an agent's context: only an app's session brings instructions, which are the app's own.
	if app == "" && body.Instructions != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Skalet's own turns take no instructions: what you ask goes to the runtime as it is."))
		return
	}
	body.Prompt = strings.TrimSpace(body.Prompt)
	if err := tasksandbox.CheckInput(body.Prompt, body.Instructions); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid request: "+err.Error()+"."))
		return
	}
	if app != "" && !s.sessionRuntimeAllowed(app, body.Runtime) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "This app did not request that runtime."))
		return
	}
	if problem := s.taskRuntimeProblem(); problem != "" {
		web.ReplyError(w, web.Fail(http.StatusServiceUnavailable, problem))
		return
	}
	if len(body.Files) > 0 {
		if err := s.turnFiles(app, body.Folder, body.Files); err != nil {
			web.ReplyError(w, err)
			return
		}
	}
	turn := newTurn()
	body.Turn = turn
	names, ask, err := turnTools(app, body.Tools)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	var grants map[string]toolSource // nil: Skalet's own turn, which may call every tool
	var unavailable []string
	switch {
	case body.Folder == "none":
		grants = map[string]toolSource{} // a turn with no folder has no tools, Skalet's own as an app's
	case app == "" && names == nil:
		// Skalet's own turn, naming none: every tool
	case body.SkipUnavailable:
		grants, unavailable, err = s.owner.grantTools(app, body.Folder, names)
	default:
		grants, err = s.owner.selectTools(app, body.Folder, names)
	}
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	holding(grants, ask, body.Folder)
	functions, err := s.owner.turnFunctions(app, body.Functions)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	var graph *toolgraph.Compiled
	if body.Graph != nil {
		if graph, err = s.owner.turnGraph(app, body.Graph, grants, functions); err != nil {
			web.ReplyError(w, err)
			return
		}
		// The instructions of the entry and of the nodes it sees flow down to the turn's own agent, ahead of the turn's own.
		if above := graph.Context(graph.Entry()); len(above) > 0 {
			body.Instructions = append(above, body.Instructions...)
		}
		if err := tasksandbox.CheckInput(body.Prompt, body.Instructions); err != nil {
			web.ReplyError(w, web.Fail(http.StatusBadRequest, "The entry's instructions and the turn's together are past what a runtime takes: "+err.Error()+"."))
			return
		}
	}
	if body.Folder == "none" && (len(names) > 0 || len(functions) > 0 || graph != nil || body.Session != "") {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "A turn with no folder has no tools or session."))
		return
	}
	forward, _ := json.Marshal(body.engineTurn)
	window, capability := s.owner.watch(r.Context(), turn, app, grants)
	defer s.owner.release(turn)
	s.owner.offer(turn, functions, graph)
	ctx, stopModel := context.WithCancel(r.Context())
	defer stopModel()
	headers, err := s.turnHeaders(ctx, app, body.Runtime, capability)
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusConflict, err.Error()))
		return
	}
	response, err := s.engineRequest(ctx, http.MethodPost, "/turns", forward, headers)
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
	if app == "" {
		s.Activity.Note("skalet", "Skalet", "you", body.Prompt)
	}
	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("cache-control", "no-store")
	flush := func() {
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}
	started := map[string]any{"turn": turn}
	if len(unavailable) > 0 {
		started["unavailable"] = unavailable
	}
	writeEvent(w, "turn", started)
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
			if event.name == "done" {
				// Calls already answered by the tool must reach the window before the stream ends.
				s.owner.release(turn)
				for len(window) > 0 {
					item := <-window
					writeEvent(w, item.name, item.value)
				}
			}
			// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- server-sent events, text/event-stream with nosniff, never HTML
			_, _ = w.Write(event.raw)
			flush()
			if event.name == "done" {
				if app == "" {
					s.Activity.Note("skalet", "Skalet", "reply", replyOf(event.data))
				}
				return
			}
		case item := <-window:
			writeEvent(w, item.name, item.value)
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
	response, err := s.engineRequest(r.Context(), http.MethodDelete, "/turns/"+turn, nil, nil)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	_ = response.Body.Close()
	w.WriteHeader(response.StatusCode)
}
