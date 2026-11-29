package admin

import (
	"net/http"
	"strings"
	"testing"
)

// What apps publish reaches an agent through the launcher: each app's tools, skills and formats from app_resources, and
// their skills' files among the resources, read on request.
func TestAnAppsToolsItsSkillsAndItsFormatsReachAnAgentThroughTheLauncher(t *testing.T) {
	resources := `{"id":"notes","toolsOn":false,"tools":[{"name":"add_note","description":"Add a note."}],` +
		`"skills":[{"name":"guide","description":"How to use notes.",` +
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
	if isError || !strings.Contains(every, `"name": "add_note"`) || !strings.Contains(every, "payloads.md") ||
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

// An app's tools are offered as <app>__<tool> only for an app the owner turned them on for, with their own schemas and
// annotations; a call goes through the launcher as the agent sent it, and its answer comes back as text and as
// structured content. A name that isn't an app's tool never reaches the launcher.
func TestAnAppsToolsAreOfferedOnlyOnceTheOwnerTurnedThemOn(t *testing.T) {
	notes := `{"id":"notes","name":"Notes","on":true,"tools":[` +
		`{"name":"add_note","description":"Add a note.","input":{"type":"object","properties":{"text":{"type":"string"}},` +
		`"required":["text"]}},{"name":"list_notes","description":"The notes.","input":{"type":"object"},` +
		`"annotations":{"readOnlyHint":true,"idempotentHint":true}}]}`
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/apps":                         fixed(http.StatusOK, `{"apps":[{"id":"notes"},{"id":"tasks"}]}`),
		"GET /api/apps/notes/tools":             fixed(http.StatusOK, notes),
		"GET /api/apps/tasks/tools":             fixed(http.StatusOK, `{"id":"tasks","name":"Tasks","on":false,"tools":[{"name":"add_task","description":"x","input":{"type":"object"}}]}`),
		"POST /api/apps/notes/tools/add_note":   func(body string) (int, string) { return http.StatusOK, `{"added":` + body + `}` },
		"POST /api/apps/notes/tools/list_notes": fixed(http.StatusOK, `["milk"]`),
		"POST /api/apps/tasks/tools/add_task":   fixed(http.StatusForbidden, `{"error":"Tasks's tools aren't on for your agents."}`),
	}}
	a := session(t, f,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		call(2, "notes__add_note", `{"text":"milk"}`),
		call(3, "notes__list_notes", `{}`),
		call(4, "tasks__add_task", `{}`),
		call(5, "notes__../x", `{}`),
		call(6, "Notes__add_note", `{}`),
	)
	names := map[string]map[string]any{}
	for _, item := range list(t, obj(t, a["1"]["result"])["tools"]) {
		tool := obj(t, item)
		names[str(t, tool["name"])] = tool
	}
	added, listed := names["notes__add_note"], names["notes__list_notes"]
	if added == nil || listed == nil || names["tasks__add_task"] != nil || names["skalet_info"] == nil {
		t.Fatalf("listed: %v", names)
	}
	if !strings.Contains(str(t, added["description"]), "Notes") || obj(t, added["inputSchema"])["required"] == nil ||
		obj(t, listed["annotations"])["readOnlyHint"] != true {
		t.Fatalf("add_note %v, list_notes %v", added, listed)
	}
	answer, isError := text(t, a["2"])
	structured := obj(t, obj(t, a["2"]["result"])["structuredContent"])
	if isError || !strings.Contains(answer, `"milk"`) || obj(t, structured["added"])["text"] != "milk" {
		t.Fatalf("add_note: %s %v", answer, structured)
	}
	if text, isError := text(t, a["3"]); isError || !strings.Contains(text, "milk") || obj(t, a["3"]["result"])["structuredContent"] != nil {
		t.Fatalf("an answer that isn't an object comes as text alone: %s", text)
	}
	if refused, isError := text(t, a["4"]); !isError || refused != "Tasks's tools aren't on for your agents." {
		t.Fatalf("a tool turned off: %s", refused)
	}
	for _, id := range []string{"5", "6"} {
		if bad, isError := text(t, a[id]); !isError || !strings.HasPrefix(bad, "No tool ") {
			t.Fatalf("%s: %s", id, bad)
		}
	}
	for _, r := range f.requests() {
		if strings.Contains(r.path, "..") || strings.Contains(r.path, "Notes") {
			t.Fatalf("a name that isn't an app's tool reached the launcher: %s", r.path)
		}
	}
}
