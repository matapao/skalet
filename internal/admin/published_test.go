package admin

import (
	"net/http"
	"strings"
	"testing"
)

// What apps publish reaches an agent through the launcher: each app's MCP address, skills and formats from
// app_resources, and their skills' files among the resources, read on request. Skalet passes no app's tool on.
func TestAnAppsMCPItsSkillsAndItsFormatsReachAnAgentThroughTheLauncher(t *testing.T) {
	resources := `{"id":"notes","mcp":"http://127.0.0.1:4110/mcp","skills":[{"name":"guide","description":"How to use notes.",` +
		`"files":["SKILL.md","payloads.md"],"resources":["skalet://apps/notes/skills/guide/SKILL.md",` +
		`"skalet://apps/notes/skills/guide/payloads.md"]}],"formats":[{"name":"note","path":"/.skalet/spaces/formats/note.json",` +
		`"urls":["http://127.0.0.1:4110/.skalet/spaces/formats/note.json"]}]}`
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/apps":                                 fixed(http.StatusOK, `{"apps":[{"id":"notes","name":"Notes"}]}`),
		"GET /api/apps/notes/resources":                 fixed(http.StatusOK, resources),
		"GET /api/apps/notes/skills/guide/SKILL.md":     fixed(http.StatusOK, "---\nname: guide\n---\n# Notes\n"),
		"GET /api/apps/notes/skills/guide/missing.md":   fixed(http.StatusNotFound, `{"error":"Notes has no such file in its skills."}`),
		"GET /api/apps/elsewhere/resources":             fixed(http.StatusNotFound, `{"error":"No app elsewhere."}`),
		"GET /api/apps/notes/skills/guide/payloads.md":  fixed(http.StatusOK, "# Payloads\n"),
		"GET /api/apps/notes/skills/other/SKILL.md":     fixed(http.StatusNotFound, `{"error":"Notes has no such file in its skills."}`),
		"GET /api/apps/elsewhere/skills/guide/SKILL.md": fixed(http.StatusNotFound, `{"error":"No app elsewhere."}`),
	}}
	a := session(t, f,
		call(1, "app_resources", `{}`),
		call(2, "app_resources", `{"id":"notes"}`),
		call(3, "app_resources", `{"id":"elsewhere"}`),
		call(4, "app_resources", `{"id":"Not An Id"}`),
		`{"jsonrpc":"2.0","id":5,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"skalet://apps/notes/skills/guide/SKILL.md"}}`,
		`{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"skalet://apps/notes/skills/guide/missing.md"}}`,
		`{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"skalet://apps/notes/skills/guide/../x.md"}}`,
	)
	every, isError := text(t, a["1"])
	if isError || !strings.Contains(every, `"mcp": "http://127.0.0.1:4110/mcp"`) || !strings.Contains(every, "payloads.md") ||
		!strings.Contains(every, "/.skalet/spaces/formats/note.json") {
		t.Fatalf("every app: %s", every)
	}
	if one, isError := text(t, a["2"]); isError || !strings.Contains(one, `"id": "notes"`) {
		t.Fatalf("one app: %s", one)
	}
	if missing, isError := text(t, a["3"]); !isError || missing != "No app elsewhere." {
		t.Fatalf("an app that isn't there: %s", missing)
	}
	if bad, isError := text(t, a["4"]); !isError || !strings.HasPrefix(bad, "The arguments of app_resources aren't right") {
		t.Fatalf("an id that isn't one: %s", bad)
	}
	listed := strings.Join(func() []string {
		uris := []string{}
		for _, item := range list(t, obj(t, a["5"]["result"])["resources"]) {
			uris = append(uris, str(t, obj(t, item)["uri"]))
		}
		return uris
	}(), " ")
	for _, uri := range []string{"skalet://skills/sdk/SKILL.md", "skalet://apps/notes/skills/guide/SKILL.md",
		"skalet://apps/notes/skills/guide/payloads.md"} {
		if !strings.Contains(listed, uri) {
			t.Errorf("%s isn't listed: %s", uri, listed)
		}
	}
	read := obj(t, list(t, obj(t, a["6"]["result"])["contents"])[0])
	if str(t, read["text"]) != "---\nname: guide\n---\n# Notes\n" || read["mimeType"] != "text/markdown" {
		t.Fatalf("read: %v", read)
	}
	if failure := obj(t, a["7"]["error"]); failure["message"] != "Notes has no such file in its skills." {
		t.Fatalf("a missing file: %v", failure)
	}
	if a["8"]["error"] == nil {
		t.Fatal("an address that isn't one was read")
	}
	for _, r := range f.requests() {
		if strings.Contains(r.path, "..") {
			t.Fatalf("an address that isn't one reached the launcher: %s", r.path)
		}
	}
}

// With no Skalet running, the resources are Skalet's own skills alone.
func TestWithNoSkaletTheResourcesAreSkaletsOwnSkills(t *testing.T) {
	a := session(t, nil, `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`)
	for _, item := range list(t, obj(t, a["1"]["result"])["resources"]) {
		if uri := str(t, obj(t, item)["uri"]); !strings.HasPrefix(uri, "skalet://skills/") {
			t.Fatalf("%s without a Skalet", uri)
		}
	}
}
