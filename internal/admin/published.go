package admin

// What apps publish, as Skalet's MCP server gives it: each app's tools, its skills as resources and its payload
// formats' addresses, all through the launcher's API. An app writes no MCP: its tools are functions it declares, which
// this server offers as <app>__<tool> for the apps the owner turned them on for, and calls through the launcher, which
// holds each input to the tool's schema and calls the app as the owner's agent.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/manifest"
)

// appTool is an app's tool as this server names it: the app's id, two underscores (an id has none), and the tool's
// name, within MCP's 128 characters.
var appTool = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,62})__([a-z][a-z0-9_]{0,62})$`)

// appToolList are the tools of every app the owner turned them on for, each named after its app: none when no Skalet
// runs here, or none is on.
func (s *Server) appToolList(ctx context.Context) []map[string]any {
	ids, err := s.appIDs(ctx)
	if err != nil {
		return nil
	}
	list := []map[string]any{}
	for _, id := range ids {
		var view apps.ToolsView
		if s.fetch(ctx, http.MethodGet, "/api/apps/"+id+"/tools", nil, &view) != nil || !view.On {
			continue
		}
		for _, tool := range view.Tools {
			annotations := map[string]any{"title": id + ": " + tool.Name}
			if a := tool.Annotations; a != nil {
				annotations["readOnlyHint"], annotations["destructiveHint"] = a.ReadOnlyHint, a.DestructiveHint
				annotations["idempotentHint"] = a.IdempotentHint
			}
			list = append(list, map[string]any{"name": id + "__" + tool.Name, "title": id + ": " + tool.Name,
				"description": "The app " + view.Name + "'s (" + id + "): " + tool.Description,
				"inputSchema": tool.Input, "annotations": annotations})
		}
	}
	return list
}

// callAppTool calls one app's tool through the launcher: its answer as text, and as structured content when it is an
// object; a refusal in Skalet's words.
func (s *Server) callAppTool(ctx context.Context, name string, args json.RawMessage) map[string]any {
	parts := appTool.FindStringSubmatch(name)
	if parts == nil {
		return failed("No tool " + name + ": tools/list says which there are.")
	}
	var answer json.RawMessage
	if err := s.fetch(ctx, http.MethodPost, "/api/apps/"+parts[1]+"/tools/"+parts[2], args, &answer); err != nil {
		if words, ok := errors.AsType[said](err); ok {
			return failed(words.text)
		}
		return failed(name + " didn't work.")
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, answer, "", "  ") != nil {
		return failed(name + " didn't answer JSON.")
	}
	result := map[string]any{"content": []map[string]any{{"type": "text", "text": pretty.String()}}}
	var object map[string]any
	if json.Unmarshal(answer, &object) == nil && object != nil {
		result["structuredContent"] = object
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
