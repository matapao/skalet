//go:build !first

package server

import (
	"context"
	"maps"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/inference"
)

// The inference part: endpoints the owner adds for the runtimes' models (internal/inference), the launcher's routes
// for them, and SKALET_INFERENCE with each endpoint's key for the apps the owner allowed it for. Nothing outside its
// files names it.
type inferencePart struct {
	s     *Server
	store *inference.Store
}

func newInference() *Part {
	p := &inferencePart{}
	return &Part{prepare: p.prepare, open: p.open, appEnv: p.appEnv, appChanged: p.appChanged}
}

// prepare reads the endpoints (state/inference.json, their keys in the account folder), before any app's service
// starts and asks for them.
func (p *inferencePart) prepare(s *Server) error {
	store, err := inference.Open(s.Data.State("inference.json"), s.Account, inference.NewChecker())
	if err != nil {
		return err
	}
	p.s, p.store = s, store
	return nil
}

// open adds the endpoints' routes to the launcher, once the apps they list are open.
func (p *inferencePart) open(_ context.Context, s *Server) error {
	inference.Routes(s.Launcher, p.store, p.apps)
	return nil
}

// appEnv hands an app the endpoints the owner allowed its runtimes (SKALET_INFERENCE, and their keys in variables of
// their own).
func (p *inferencePart) appEnv(a *apps.App, env map[string]string) {
	if p.store != nil {
		maps.Copy(env, p.store.Env(a.ID(), a.Manifest.Runtimes))
	}
}

// appChanged forgets what a removed app's runtimes could use.
func (p *inferencePart) appChanged(id string, removed bool) {
	if removed && p.store != nil {
		p.store.Forget(id)
	}
}

// apps are the apps whose manifests ask for runtimes, and Skalet's own sidebar, as the inference settings list them.
func (p *inferencePart) apps() []inference.App {
	if p.s == nil || p.s.Apps == nil {
		return nil
	}
	list := []inference.App{}
	if own, err := p.s.Apps.Get(engine.ID); err == nil && len(own.Manifest.Runtimes) > 0 {
		list = append(list, inference.App{ID: engine.ID, Name: "Skalet's sidebar", Runtimes: own.Manifest.Runtimes})
	}
	for _, a := range p.s.Apps.List() {
		if len(a.Manifest.Runtimes) > 0 {
			list = append(list, inference.App{ID: a.ID(), Name: a.Manifest.Name, Runtimes: a.Manifest.Runtimes})
		}
	}
	return list
}
