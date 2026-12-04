package admin

// What apps publish, as Skalet's MCP server gives it: each app's skills as resources and its payload formats'
// addresses; and the connectors' tools the owner offers, named gw___<connector>__<tool>, called through the launcher,
// which holds each input to the tool's schema. All through the launcher's API.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/manifest"
)

// connectorPrefix begins every connector's tool's name, as the launcher names them.
const connectorPrefix = "gw___"

// connectorToolList are the connectors' tools the owner offers: none when no Skalet runs here.
func (s *Server) connectorToolList(ctx context.Context) []map[string]any {
	var connectors struct{ Tools []map[string]any }
	if s.fetch(ctx, http.MethodGet, "/api/connector-tools", nil, &connectors) != nil {
		return nil
	}
	return connectors.Tools
}

// callConnectorTool calls one connector's tool through the launcher: its result as the connector gave it; a refusal
// in Skalet's words.
func (s *Server) callConnectorTool(ctx context.Context, name string, args json.RawMessage) map[string]any {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if !json.Valid(args) {
		return failed("Invalid connector arguments.")
	}
	reply, err := s.asking(ctx, "/api/connector-tools", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return failed(err.Error())
	}
	var result map[string]any
	if json.Unmarshal(reply, &result) != nil || result == nil {
		return failed(name + " didn't answer a tool's result.")
	}
	return result
}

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
