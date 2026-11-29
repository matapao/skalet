package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"skalet.app/skalet/internal/inference"
)

// The inference endpoint tools, through the launcher's inference API (internal/inference). An endpoint's key never
// passes here: add_endpoint takes none (schemas/admin.schema.json), and no answer carries one.

// inferenceView is GET /api/inference, as these tools read it.
type inferenceView struct {
	Endpoints []inference.Endpoint `json:"endpoints"`
	Apps      []appChoices         `json:"apps"`
	Runtimes  json.RawMessage      `json:"runtimes"`
}

type appChoices struct {
	ID       string                    `json:"id"`
	Name     string                    `json:"name"`
	Runtimes map[string]runtimeChoices `json:"runtimes"`
}

type runtimeChoices struct {
	Allowed []inference.Given `json:"allowed"`
	Default *inference.Given  `json:"default"`
}

func (s *Server) inference(ctx context.Context) (inferenceView, error) {
	var view inferenceView
	if err := s.fetch(ctx, http.MethodGet, "/api/inference", nil, &view); err != nil {
		return view, err
	}
	return view, nil
}

func (s *Server) endpoints(ctx context.Context, _ json.RawMessage) (any, error) {
	view, err := s.inference(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"endpoints": view.Endpoints}, nil
}

type endpointArgs struct {
	ID string `json:"id"`
}

func (s *Server) checkEndpoint(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[endpointArgs](raw)
	if err != nil {
		return nil, err
	}
	var e inference.Endpoint
	if err := s.fetch(ctx, http.MethodPost, "/api/inference/endpoints/"+a.ID+"/check", nil, &e); err != nil {
		return nil, err
	}
	return e, nil
}

func (s *Server) addEndpoint(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}](raw)
	if err != nil {
		return nil, err
	}
	var e inference.Endpoint
	if err := s.fetch(ctx, http.MethodPost, "/api/inference/endpoints", map[string]string{"name": a.Name, "url": a.URL}, &e); err != nil {
		return nil, err
	}
	return e, nil
}

func (s *Server) removeEndpoint(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[endpointArgs](raw)
	if err != nil {
		return nil, err
	}
	if err := s.fetch(ctx, http.MethodDelete, "/api/inference/endpoints/"+a.ID, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"removed": a.ID}, nil
}

func (s *Server) choices(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[struct {
		App string `json:"app"`
	}](raw)
	if err != nil {
		return nil, err
	}
	view, err := s.inference(ctx)
	if err != nil {
		return nil, err
	}
	list := view.Apps
	if a.App != "" {
		list = slices.DeleteFunc(slices.Clone(list), func(c appChoices) bool { return c.ID != a.App })
		if len(list) == 0 {
			return nil, said{"No app " + a.App + " asks for a runtime."}
		}
	}
	return map[string]any{"apps": list, "runtimes": view.Runtimes}, nil
}

// choice is one model of one endpoint, as the launcher takes it (schemas/inference-app.schema.json).
type choice struct {
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
}

type runtimeBody struct {
	Allowed []choice `json:"allowed"`
	Default *choice  `json:"default"`
}

func choiceOf(g inference.Given) choice { return choice{Endpoint: g.Provider, Model: g.Model} }

// setChoice changes one runtime of one app, and keeps the app's other runtimes as they are: the launcher takes an
// app's choices whole, so this reads them first.
func (s *Server) setChoice(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[struct {
		App     string   `json:"app"`
		Runtime string   `json:"runtime"`
		Allowed []choice `json:"allowed"`
		Default *choice  `json:"default"`
	}](raw)
	if err != nil {
		return nil, err
	}
	view, err := s.inference(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(view.Apps, func(c appChoices) bool { return c.ID == a.App })
	if at < 0 {
		return nil, said{"No app " + a.App + " asks for a runtime."}
	}
	app := view.Apps[at]
	if _, asks := app.Runtimes[a.Runtime]; !asks {
		return nil, said{a.App + " doesn't ask for " + a.Runtime + "."}
	}
	body := map[string]runtimeBody{}
	for runtime, current := range app.Runtimes {
		kept := runtimeBody{Allowed: []choice{}}
		for _, g := range current.Allowed {
			kept.Allowed = append(kept.Allowed, choiceOf(g))
		}
		if current.Default != nil {
			d := choiceOf(*current.Default)
			kept.Default = &d
		}
		body[runtime] = kept
	}
	allowed := a.Allowed
	if allowed == nil {
		allowed = []choice{}
	}
	body[a.Runtime] = runtimeBody{Allowed: allowed, Default: a.Default}
	var after inferenceView
	if err := s.fetch(ctx, http.MethodPut, "/api/inference/apps/"+a.App, map[string]any{"runtimes": body}, &after); err != nil {
		return nil, err
	}
	for _, c := range after.Apps {
		if c.ID == a.App {
			return c, nil
		}
	}
	return map[string]any{"app": a.App}, nil
}
