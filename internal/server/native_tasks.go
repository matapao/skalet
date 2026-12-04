package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"strings"
	"time"

	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/web"
)

func (s *Server) taskIsolationStatus(w http.ResponseWriter, _ *http.Request) {
	web.Reply(w, http.StatusOK, map[string]any{
		"available": s.taskRunner != nil, "backend": tasksandbox.Backend(),
		"problem": s.taskRuntimeProblem(), "verification": s.taskCheck,
	})
}

// runIsolated runs a session's turn. own is whether the session runs on its runtime's own sign-in: a resumed session's,
// as it began; a new session's, set here (nativeModel).
func (s *Server) runIsolated(ctx context.Context, turn, capability string, access *turnAccess, task tasksandbox.Turn, program string, own *bool, emit func(tasksandbox.Event) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := access.afterTurn(cancel)
	defer stop()
	model, key, err := s.nativeModel(ctx, access.app, task.Runtime, task.Resume, own)
	if err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return errors.New("cannot open the task gateway")
	}
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		_ = listener.Close()
		return errors.New("invalid task gateway address")
	}
	relay := turnGateway{server: s, host: addr.String(), token: rand.Text() + rand.Text(), turn: turn, capability: capability, modelKey: key}
	gateway := &http.Server{Handler: relay, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() { _ = gateway.Serve(listener) }()
	defer func() { _ = gateway.Close(); _ = listener.Close() }()
	return s.taskRunner.Run(ctx, task, program, model, relay.token, addr.Port, emit)
}

// nativeModel is what a session's runtime runs on, with the key of its grant at the model door: the default model the
// owner chose for the caller's runtime, or, without one, the runtime's own sign-in, in its own folder, and no key. A
// resumed session runs on what it began on (own), its state being there; a new one sets own. An app whose traffic the
// Door reviews has no session without that model: its runtime would reach its maker past the Door.
func (s *Server) nativeModel(ctx context.Context, caller, runtime string, resumed bool, own *bool) (tasksandbox.Model, string, error) {
	id := caller
	if id == "" {
		id = engine.ID
	}
	a, err := s.Apps.Get(id)
	if err != nil {
		return tasksandbox.Model{}, "", err
	}
	env := map[string]string{}
	s.each(func(p *Part) {
		if p.runtimeEnv != nil {
			maps.Copy(env, p.runtimeEnv(ctx, id, []string{runtime}))
		}
	})
	var defaults map[string]struct {
		Model string `json:"model"`
	}
	door := caller != "" && a.Manifest.Door
	if !resumed {
		*own = (json.Unmarshal([]byte(env["SKALET_INFERENCE"]), &defaults) != nil || defaults[runtime].Model == "") && !door
	}
	if *own && door {
		return tasksandbox.Model{}, "", errors.New("this session runs on its runtime's own sign-in, which the Door doesn't review")
	}
	if *own {
		folder, err := s.Runtimes.Folder(runtime)
		if err != nil {
			return tasksandbox.Model{}, "", err
		}
		return tasksandbox.Model{Own: folder}, "", nil
	}
	scoped, err := s.modelCredentials(ctx, id, runtime, env, door)
	if err != nil {
		return tasksandbox.Model{}, "", err
	}
	key := scoped[modelAccessVar]
	value, _ := s.models.live.Load(key)
	model, ok := value.(modelRoute)
	if !ok {
		return tasksandbox.Model{}, "", errors.New("gateway model grant expired")
	}
	return tasksandbox.Model{Name: model.model}, key, nil
}

// Receive only the allowed protocol operations. A runtime cannot pick a host, turn,
// tool capability or upstream credential by supplying a URL, a query or a header.
type turnGateway struct {
	server                                  *Server
	host, token, turn, capability, modelKey string
}

// runtimeHeaders are the headers a runtime's request keeps on its way on: what its protocols carry, never a
// credential of its own.
var runtimeHeaders = []string{"Content-Type", "Accept", "Anthropic-Version", "Anthropic-Beta", "OpenAI-Beta"}

// runtimeToken is the credential a runtime's request carries, as its protocol sends it: a bearer token, or an API key.
func runtimeToken(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		token = r.Header.Get("X-Api-Key")
	}
	return token
}

func (g turnGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := runtimeToken(r)
	if r.Host != g.host || (r.URL.IsAbs() && (r.URL.Scheme != "http" || r.URL.Host != g.host)) ||
		r.URL.User != nil || r.URL.RawPath != "" || (r.Method != http.MethodPost && (r.Method != http.MethodGet || r.URL.Path != "/mcp")) ||
		!owner.Equal(g.token, token) {
		http.Error(w, "Task gateway access denied.", http.StatusForbidden)
		return
	}
	forward := r.Clone(r.Context())
	forward.Header = make(http.Header)
	for _, name := range runtimeHeaders {
		if value := r.Header.Get(name); value != "" {
			forward.Header.Set(name, value)
		}
	}
	switch r.URL.Path {
	case "/mcp":
		if r.URL.RawQuery != "" {
			http.Error(w, "Invalid task request.", http.StatusBadRequest)
			return
		}
		forward.URL.RawQuery = "turn=" + g.turn
		forward.Header.Set("Authorization", "Bearer "+g.capability)
		g.server.owner.ServeHTTP(w, forward)
	case "/v1/messages", "/v1/messages/count_tokens", "/v1/responses":
		if g.modelKey == "" { // a runtime on its own sign-in reaches its maker itself
			http.NotFound(w, r)
			return
		}
		forward.URL.Path = modelDoorPath + r.URL.Path
		forward.Header.Set("Authorization", "Bearer "+g.modelKey)
		g.server.modelDoor(w, forward)
	default:
		http.NotFound(w, r)
	}
}
