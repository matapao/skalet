package server

import (
	"strings"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/manifest"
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

// suggestions are what Skalet's state suggests now: for every app, or for the one just opened. They come from rules
// over the state, not from a model.
func (s *Server) suggestions(app string) []Suggestion {
	if !s.Settings.Get().Suggestions || s.Apps == nil {
		return []Suggestion{}
	}
	list := []Suggestion{}
	all := s.Apps.List()
	if len(all) == 0 {
		return append(list, Suggestion{ID: "install", Text: "Skalet has no apps yet.",
			Action: &Action{Label: "Add an app", Open: "add"}})
	}
	guests := []string{}
	for _, a := range all {
		if app != "" && a.ID() != app {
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
		for _, listener := range a.Manifest.Listeners {
			if listener.Audience == manifest.LAN {
				guests = append(guests, name)
				break
			}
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
	if len(guests) > 0 && !s.Settings.Get().LAN {
		list = append(list, Suggestion{ID: "lan", Text: "Guests on this network could open " + strings.Join(guests, ", ") + ".",
			Action: &Action{Label: "Let them in", Method: "POST", Path: "/api/settings", Body: map[string]bool{"lan": true}}})
	}
	return list
}
