package server

import (
	"context"
	"encoding/json"
	"flag"
	"maps"
	"slices"
	"strings"

	"skalet.app/skalet/internal/settings"
)

// Part is one of the features a build carries beyond Skalet's own, and everything it adds to it. Skalet goes through
// every part at each point below, and names none: a build without a part has none of it, its code included. Which
// parts a build carries is its variant's composition (variant_full.go, variant_first.go), and each part is in files
// of its own, built with that variant only.
type Part struct {
	// Flags adds the part's own flags to serve's.
	Flags func(flags *flag.FlagSet)
	// prepare reads the part's own state as Skalet prepares, before any app opens.
	prepare func(s *Server) error
	// open opens the part once the launcher listens and the apps are open: its routes, what it starts.
	open func(ctx context.Context, s *Server) error
	// close closes it as Skalet stops, once the apps have.
	close func(ctx context.Context)
	// started adds its fields to the start-up line.
	started func(line map[string]any)
	// status adds its fields to the settings the launcher shows (GET /api/settings).
	status func(status map[string]any)
	// changed applies what its fields of a settings' update ask (the fields its schema fragment adds), once kept.
	changed func(ctx context.Context, update map[string]json.RawMessage) error
	// runtimeEnv gives the task engine, for one turn, only the runtime settings the owner chose for that app's runtimes.
	runtimeEnv func(ctx context.Context, id string, runtimes []string) map[string]string
	// appChanged follows an app updated or removed.
	appChanged func(id string, removed bool)
	// suggest is what it suggests: for every app, or for the one just opened ("" for Skalet's own).
	suggest func(app string) []Suggestion
	// asks are what it answers in the sidebar, by the words asked (lower case, one space between words).
	asks map[string]func(ctx context.Context) Answer
	// help is what it says it does, after Skalet's own help.
	help string
	// tools are the owner's tools it adds, which only Skalet's engine is given.
	tools []ownerTool
}

// ownerTool is one of the owner's tools: what tools/list shows of it, and its call.
type ownerTool struct {
	spec map[string]any
	call func(ctx context.Context, turn string, arguments json.RawMessage) map[string]any
}

// each runs do for every part of this Skalet.
func (s *Server) each(do func(p *Part)) {
	for _, p := range s.parts {
		do(p)
	}
}

// openParts opens every part, in the composition's order.
func (s *Server) openParts(ctx context.Context) error {
	for _, p := range s.parts {
		if p.open != nil {
			if err := p.open(ctx, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// closeParts closes every part, last opened first.
func (s *Server) closeParts(ctx context.Context) {
	for _, p := range slices.Backward(s.parts) {
		if p.close != nil {
			p.close(ctx)
		}
	}
}

// partsStatus adds every part's fields to the settings the launcher shows.
func (s *Server) partsStatus(status map[string]any) {
	s.each(func(p *Part) {
		if p.status != nil {
			p.status(status)
		}
	})
}

// partsChanged hands every part the fields of a settings' update its schema fragment added; one that refuses stops it.
func (s *Server) partsChanged(ctx context.Context, update settings.Update) error {
	if len(update.Rest) == 0 {
		return nil
	}
	for _, p := range s.parts {
		if p.changed != nil {
			if err := p.changed(ctx, maps.Clone(update.Rest)); err != nil {
				return err
			}
		}
	}
	return nil
}

// partsHelp is what every part says it does, after Skalet's own help.
func (s *Server) partsHelp() string {
	said := []string{}
	s.each(func(p *Part) {
		if p.help != "" {
			said = append(said, p.help)
		}
	})
	return strings.Join(said, " ")
}

// partAsk is the part's answer to words asked in the sidebar, if a part knows them.
func (s *Server) partAsk(ctx context.Context, words string) (Answer, bool) {
	for _, p := range s.parts {
		if answer := p.asks[words]; answer != nil {
			return answer(ctx), true
		}
	}
	return Answer{}, false
}
