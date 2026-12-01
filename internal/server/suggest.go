package server

import (
	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/runtimes"
)

// Suggestion is what the launcher's bottom bar offers, when the owner has turned suggestions on: a sentence, and an
// action the launcher can take with one click.
type Suggestion struct {
	ID     string  `json:"id"`
	Text   string  `json:"text"`
	Action *Action `json:"action,omitempty"`
}

// Action is what one click on a suggestion does: a call to the launcher's own API, or one of the launcher's dialogs
// opened (Open, its id).
type Action struct {
	Label  string `json:"label"`
	Method string `json:"method,omitempty"`
	Path   string `json:"path,omitempty"`
	Body   any    `json:"body,omitempty"`
	Open   string `json:"open,omitempty"`
}

// suggestions are what Skalet's state suggests now: Skalet's own and every app's, or those of the one just opened; each
// only where the owner has that one's suggestions on, and what the parts of the build suggest as Skalet's own. They
// come from rules over the state, not from a model.
func (s *Server) suggestions(app string) []Suggestion {
	if s.Apps == nil {
		return []Suggestion{}
	}
	on := s.Settings.Get().Suggestions
	list := []Suggestion{}
	all := s.Apps.List()
	if len(all) == 0 {
		if !on.For("") {
			return list
		}
		return append(list, Suggestion{ID: "install", Text: "Skalet has no apps yet.",
			Action: &Action{Label: "Add an app", Open: "add"}})
	}
	for _, a := range all {
		if (app != "" && a.ID() != app) || !on.For(a.ID()) {
			continue
		}
		state, problem := a.State()
		name := a.Manifest.Name
		switch {
		case state == apps.Crashed:
			list = append(list, Suggestion{ID: "start:" + a.ID(), Text: name + " stopped after crashing. Its log says why.",
				Action: &Action{Label: "Start " + name + " again", Method: "POST", Path: "/api/apps/" + a.ID() + "/start"}})
		case problem != "" && state != apps.Running:
			list = append(list, Suggestion{ID: "problem:" + a.ID(), Text: name + ": " + problem + "."})
		}
		if app != "" {
			for _, id := range a.Manifest.Runtimes {
				// As last checked, without running the runtime's program now.
				d, signedIn := runtimes.Find(id), s.Runtimes.Known(id)
				if d != nil && (signedIn == nil || !*signedIn) {
					list = append(list, Suggestion{ID: "runtime:" + a.ID() + ":" + id, Text: name + " works with " + d.Name +
						": sign in to it once in Settings, and every app that asks for it can use it."})
				}
			}
		}
	}
	if on.For("") {
		s.each(func(p *Part) {
			if p.suggest != nil {
				list = append(list, p.suggest(app)...)
			}
		})
	}
	return list
}
