package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/web"
)

const modelDoorPath = "/.skalet/model"
const modelAccessVar = "SKALET_INFERENCE_KEY_DOOR"

type modelRoute struct {
	app, provider, model, runtime, url, key string
	life                                    context.Context
	door                                    bool
}
type modelRoutes struct{ live sync.Map }

// modelClient carries an endpoint's key, so it never follows a redirect: Go's own client keeps a custom header such as
// X-Api-Key on the next request, wherever the redirect sends it.
var modelClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Only the selected model is exposed to this turn. The worker receives a per-turn local credential.
// Provider sign-ins are inserted after the owner approves the complete model request.
func (s *Server) modelSettings(ctx context.Context, app, runtime string, env map[string]string) (map[string]string, error) {
	return s.modelCredentials(ctx, app, runtime, env, true)
}

func (s *Server) modelCredentials(ctx context.Context, app, runtime string, env map[string]string, door bool) (map[string]string, error) {
	var sets map[string]map[string]any
	if json.Unmarshal([]byte(env["SKALET_INFERENCE"]), &sets) != nil {
		return nil, errors.New("choose a gateway inference endpoint as the default model for this runtime")
	}
	selected := sets[runtime]
	model, _ := selected["model"].(string)
	address, _ := selected["url"].(string)
	provider, _ := selected["provider"].(string)
	variable, _ := selected["keyVariable"].(string)
	u, err := url.Parse(address)
	if selected == nil || model == "" || provider == "" || err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("this session needs a default gateway model")
	}
	token := appdoor.ID() + appdoor.ID()
	access := modelRoute{app: app, provider: provider, model: model, runtime: runtime, url: strings.TrimRight(address, "/"), key: env[variable], life: ctx, door: door}
	s.models.live.Store(token, access)
	context.AfterFunc(ctx, func() { s.models.live.Delete(token) })
	delete(selected, "allowed")
	selected["url"] = web.Loopback(s.launcherPort) + modelDoorPath
	selected["keyVariable"] = modelAccessVar
	copyModel := maps.Clone(selected)
	selected["allowed"] = []any{copyModel}
	data, err := json.Marshal(map[string]any{runtime: selected})
	if err != nil {
		return nil, err
	}
	return map[string]string{"SKALET_INFERENCE": string(data), modelAccessVar: token}, nil
}
func (s *Server) modelDoor(w http.ResponseWriter, r *http.Request) {
	value, _ := s.models.live.Load(runtimeToken(r))
	route, ok := value.(modelRoute)
	if !ok {
		http.Error(w, "This model session is unavailable.", http.StatusForbidden)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, modelDoorPath)
	beta := route.runtime == "claude-code" && r.URL.RawQuery == "beta=true"
	if route.life.Err() != nil || (r.URL.RawQuery != "" && !beta) || (route.runtime == "codex" && path != "/v1/responses") || (route.runtime == "claude-code" && path != "/v1/messages" && path != "/v1/messages/count_tokens") {
		http.Error(w, "This model operation is unavailable.", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(route.life, cancel) //nolint:contextcheck // The grant lifetime also cancels this HTTP request.
	defer stop()
	body, err := appdoor.ReadPacket(r.Body)
	var request struct {
		Model string `json:"model"`
	}
	if err != nil || json.Unmarshal(body, &request) != nil || request.Model != route.model {
		http.Error(w, "Invalid model request.", http.StatusBadRequest)
		return
	}
	headers := make(http.Header)
	for _, name := range runtimeHeaders {
		if v := r.Header.Get(name); v != "" {
			headers.Set(name, v)
		}
	}
	crossing := appdoor.Route{App: route.app, Peer: route.provider, Operation: path, Direction: appdoor.Out, Exchange: appdoor.ID()}
	destination := route.url + path
	if beta {
		destination += "?beta=true"
	}
	packet, err := s.modelPacket(ctx, route.door, crossing, appdoor.Packet{Method: "POST", URL: destination, Headers: headers, Body: appdoor.Pack(body)})
	if err != nil || ctx.Err() != nil {
		http.Error(w, "The Door declined the model request.", http.StatusForbidden)
		return
	}
	released, err := packet.Body.Bytes()
	if err != nil {
		http.Error(w, "Invalid model packet.", http.StatusBadRequest)
		return
	}
	upstream, err := http.NewRequestWithContext(ctx, http.MethodPost, packet.URL, bytes.NewReader(released))
	if err != nil {
		http.Error(w, "Invalid model endpoint.", http.StatusBadRequest)
		return
	}
	for name, values := range packet.Headers {
		for _, v := range values {
			upstream.Header.Add(name, v)
		}
	}
	if route.key != "" {
		upstream.Header.Set("Authorization", "Bearer "+route.key)
		if route.runtime == "claude-code" {
			upstream.Header.Set("X-Api-Key", route.key)
		}
	}
	res, err := modelClient.Do(upstream) // #nosec G704 -- the fixed owner-configured model endpoint, no redirects
	if err != nil {
		http.Error(w, "No model response.", http.StatusBadGateway)
		return
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := appdoor.ReadPacket(res.Body)
	if err != nil {
		http.Error(w, "Model reply exceeds the Door limit.", http.StatusBadGateway)
		return
	}
	crossing.Direction = appdoor.In
	reply, err := s.modelPacket(ctx, route.door, crossing, appdoor.Packet{Status: res.StatusCode, Headers: http.Header{"Content-Type": []string{res.Header.Get("Content-Type")}}, Body: appdoor.Pack(raw)})
	if err != nil {
		http.Error(w, "The Door declined the model reply.", http.StatusForbidden)
		return
	}
	data, err := reply.Body.Bytes()
	if err != nil {
		http.Error(w, "Invalid model reply.", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", reply.Headers.Get("Content-Type"))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(reply.Status)
	// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- approved model protocol bytes on a token-authenticated route
	_, _ = w.Write(data) // #nosec G705 -- the approved model result to its authenticated runtime
}

func (s *Server) modelPacket(ctx context.Context, door bool, route appdoor.Route, p appdoor.Packet) (appdoor.Packet, error) {
	if door {
		return s.Door.Packet(ctx, route, p)
	}
	return p, ctx.Err()
}
