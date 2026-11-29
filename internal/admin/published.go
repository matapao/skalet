package admin

// What apps publish, as Skalet's MCP server gives it: each app's own MCP server's address, its skills as resources and
// its payload formats' addresses, all through the launcher's API. Skalet passes no app's tools on: an agent connects
// to an app's MCP server itself, at the address given.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/manifest"
)

// appResources is app_resources: what one app publishes, or every app.
func (s *Server) appResources(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[appArgs](raw)
	if err != nil {
		return nil, err
	}
	ids := []string{a.ID}
	if a.ID == "" {
		if ids, err = s.appIDs(ctx); err != nil {
			return nil, err
		}
	}
	list := []apps.Resources{}
	for _, id := range ids {
		var r apps.Resources
		if err := s.fetch(ctx, http.MethodGet, "/api/apps/"+id+"/resources", nil, &r); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return map[string]any{"apps": list}, nil
}

// appIDs are the installed apps' ids.
func (s *Server) appIDs(ctx context.Context) ([]string, error) {
	var listed struct {
		Apps []apps.View `json:"apps"`
	}
	if err := s.fetch(ctx, http.MethodGet, "/api/apps", nil, &listed); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, view := range listed.Apps {
		ids = append(ids, view.ID)
	}
	return ids, nil
}

// appSkills are the files of the apps' skills as resources, beside Skalet's own: none when no Skalet runs here.
func (s *Server) appSkills(ctx context.Context) []map[string]string {
	ids, err := s.appIDs(ctx)
	if err != nil {
		return nil
	}
	list := []map[string]string{}
	for _, id := range ids {
		var r apps.Resources
		if s.fetch(ctx, http.MethodGet, "/api/apps/"+id+"/resources", nil, &r) != nil {
			continue
		}
		for _, skill := range r.Skills {
			for _, file := range skill.Files {
				description := ""
				if file == "SKILL.md" {
					description = skill.Description
				}
				list = append(list, map[string]string{"uri": manifest.SkillURI(id, skill.Name, file),
					"name": id + "/" + skill.Name + "/" + strings.TrimSuffix(file, ".md"), "mimeType": "text/markdown",
					"description": description})
			}
		}
	}
	return list
}

// readAppSkill reads one file of an app's skill by its address, through the launcher.
func (s *Server) readAppSkill(ctx context.Context, uri string) (string, error) {
	app, skill, file, ok := manifest.ParseSkillURI(uri)
	if !ok {
		return "", said{"No resource " + uri + "."}
	}
	var text string
	if err := s.fetch(ctx, http.MethodGet, "/api/apps/"+app+"/skills/"+skill+"/"+file, nil, &text); err != nil {
		return "", err
	}
	return text, nil
}
