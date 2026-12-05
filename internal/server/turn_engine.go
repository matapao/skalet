package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"skalet.app/skalet/internal/runtimes"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/web"
)

type runtimeChoice struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

func choices(values ...string) map[string]any {
	opts := make([]runtimeChoice, 0, len(values))
	for _, v := range values {
		label := strings.ToUpper(v[:1]) + v[1:]
		if v == "xhigh" {
			label = "Extra high"
		}
		opts = append(opts, runtimeChoice{v, label})
	}
	return map[string]any{"options": opts}
}
func efforts(id string) []string {
	if id == "codex" {
		return []string{"minimal", "low", "medium", "high", "xhigh", "max"}
	}
	return []string{"low", "medium", "high", "xhigh", "max"}
}

// readiness is whether a runtime can run a turn here, as the launcher, an app's page and the suggestions see it: ready,
// or why not, Skalet's isolation first, then the runtime's program.
type readiness struct {
	Ready  bool   `json:"ready"`
	Detail string `json:"detail,omitempty"`
}

func (s *Server) runtimeReady(id string) readiness {
	detail := s.taskRuntimeProblem()
	if detail == "" && s.taskRunner != nil {
		if _, err := s.taskRunner.Program(s.Runtimes.Program(id)); err != nil {
			detail = err.Error()
		}
	}
	return readiness{Ready: detail == "", Detail: detail}
}

func (s *Server) nativeEngineRequest(ctx context.Context, method, path string, body []byte, headers http.Header) (*http.Response, error) {
	if s.taskRunner == nil {
		return nil, web.Fail(503, taskIsolationRequired)
	}
	if path == "/runtimes" && method == http.MethodGet {
		views := []map[string]any{}
		for _, d := range runtimes.Drivers {
			ready := s.runtimeReady(d.ID)
			view := map[string]any{"id": d.ID, "name": d.Name, "ready": ready.Ready, "model": choices(), "effort": choices(efforts(d.ID)...)}
			if !ready.Ready {
				view["detail"] = ready.Detail
			}
			views = append(views, view)
		}
		raw, _ := json.Marshal(map[string]any{"runtimes": views})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw))}, nil
	}
	if turn, ok := strings.CutPrefix(path, "/turns/"); ok && method == http.MethodDelete {
		s.owner.mu.Lock()
		a := s.owner.opens[turn]
		if a != nil {
			a.stop()
		}
		s.owner.mu.Unlock()
		if a == nil {
			return nil, web.Fail(404, "No such turn.")
		}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	}
	var t engineTurn
	var driver *runtimes.Driver
	if path == "/turns" && method == http.MethodPost && json.Unmarshal(body, &t) == nil {
		driver = runtimes.Find(t.Runtime)
	}
	if driver == nil || t.Prompt == "" || (t.Model != "" && !slices.Contains([]string{"fast", "balanced", "strong"}, t.Model)) || (t.Effort != "" && !slices.Contains(efforts(t.Runtime), t.Effort)) {
		return nil, web.Fail(400, "Invalid turn or runtime settings.")
	}
	token := headers.Get("X-Skalet-Session-Capability")
	access, ok := s.owner.authorized(t.Turn, token)
	if !ok || access == nil || access.life == nil || access.life.Err() != nil || access.app != headers.Get("X-Skalet-Session-App") || (access.app != "" && !s.sessionRuntimeAllowed(access.app, t.Runtime)) {
		return nil, web.Fail(403, "This turn has no live runtime grant.")
	}
	// A turn answering another runs in the asking turn's slot, which waits for it; asks bound their own (turn_asks.go).
	slotted := s.owner.readsOf(access) == ""
	if slotted {
		select {
		case s.turnSlots <- struct{}{}:
		default:
			return nil, web.Fail(429, "Skalet runs "+strconv.Itoa(turnsAtOnce)+" turns at once, and they are all running.")
		}
	}
	free := func() {
		if slotted {
			<-s.turnSlots
		}
	}
	program, err := s.taskRunner.Program(s.Runtimes.Program(t.Runtime))
	if err != nil {
		free()
		return nil, web.Fail(http.StatusServiceUnavailable, driver.Name+" isn't ready: "+err.Error()+".")
	}
	if !access.native.CompareAndSwap(false, true) {
		free()
		return nil, web.Fail(http.StatusConflict, "This turn has already started.")
	}
	reader, writer := io.Pipe()
	go func() {
		defer func() { free(); _ = writer.Close() }()
		run, cancel := context.WithCancel(ctx)
		stop := access.afterTurn(cancel)
		defer cancel()
		defer stop()
		text, err := s.runEngineTurn(run, t, token, access, program, writer)
		writeEvent(writer, "done", turnEnd(text, err, run.Err() != nil))
	}()
	return &http.Response{StatusCode: 200, Body: reader}, nil
}

func (s *Server) runEngineTurn(ctx context.Context, t engineTurn, token string, access *turnAccess, program string, w io.Writer) (string, error) {
	if reads := s.owner.readsOf(access); reads != "" || t.Folder == "none" {
		return s.runScratch(ctx, t, token, access, program, reads, w)
	}
	work, err := s.taskRunner.OpenWorkspace(ctx, access.app, t.Runtime, t.Folder, t.Session)
	if err != nil {
		return "", err
	}
	defer work.Close()
	s.owner.working(access, work.Folder)
	task := tasksandbox.Turn{Runtime: t.Runtime, Prompt: t.Prompt, Instructions: t.Instructions, Session: work.Session, Folder: work.Folder, Effort: t.Effort,
		Resume: t.Session != "", Files: t.Files}
	text := ""
	err = s.runIsolated(ctx, t.Turn, token, access, task, program, &work.Own, func(e tasksandbox.Event) error {
		switch e.Type {
		case "session":
			if err := work.Bind(e.Session); err != nil {
				return err
			}
			writeEvent(w, "session", map[string]string{"session": e.Session})
		case "text":
			text = e.Text
			writeEvent(w, "text", map[string]string{"text": text})
		}
		return ctx.Err()
	})
	return text, err
}

// turnEnd is a turn's done event: its reply, or why there is none. A session without its workspace, and a workspace
// another turn holds, each end in a word of their own, so an app can start anew or wait.
func turnEnd(text string, err error, cancelled bool) map[string]any {
	done := map[string]any{"ok": err == nil, "text": text}
	switch {
	case errors.Is(err, tasksandbox.ErrUnknownSession):
		done["ended"] = "session-not-found"
		done["error"] = "This session has no workspace for this app and runtime."
	case errors.Is(err, tasksandbox.ErrWorkspaceBusy):
		done["ended"] = "workspace-busy"
		done["error"] = "This workspace already has an active turn."
	case err != nil:
		done["error"] = "The isolated runtime could not complete the turn."
	}
	if cancelled {
		done["cancelled"] = true
	}
	return done
}

// runScratch runs a turn that keeps nothing in a new scratch folder, removed after: one answering another, reading
// the asking turn's folder as its working folder, or one with no folder at all. Each is a new session, never resumed.
func (s *Server) runScratch(ctx context.Context, t engineTurn, token string, access *turnAccess, program, reads string, w io.Writer) (string, error) {
	folder, remove, err := s.taskRunner.Scratch(ctx)
	if err != nil {
		return "", err
	}
	defer remove()
	task := tasksandbox.Turn{Runtime: t.Runtime, Prompt: t.Prompt, Instructions: t.Instructions, Session: tasksandbox.NewSession(), Folder: folder, Effort: t.Effort, Reads: reads}
	text, own := "", false
	err = s.runIsolated(ctx, t.Turn, token, access, task, program, &own, func(e tasksandbox.Event) error {
		if e.Type == "text" {
			text = e.Text
			writeEvent(w, "text", map[string]string{"text": text})
		}
		return ctx.Err()
	})
	return text, err
}
