package spaces

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/manifest"
)

// An agent in an app's space reads Skalet's skills and that app's own, and never another app's.
func TestAnAgentReadsItsSpacesAppsSkillsAndNoOthers(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space, failure := r.k.Open(testApp(manifest.Limits{}), Open{Rules: sharedState(), Listener: "main"}, "app")
	if failure != nil {
		t.Fatal(failure)
	}
	own := map[string][]Guide{
		"test":  {{URI: "skalet://apps/test/skills/moves/SKILL.md", Name: "test/moves/SKILL.md", Text: "# Moves"}},
		"other": {{URI: "skalet://apps/other/skills/secret/SKILL.md", Name: "other/secret/SKILL.md", Text: "# Secret"}},
	}
	door := &MCPDoor{K: r.k, Guides: []Guide{{URI: "skalet://skills/spaces/SKILL.md", Name: "spaces/SKILL", Text: "# Spaces"}},
		AppGuides: func(app string) []Guide { return own[app] }}
	server := httptest.NewServer(door)
	defer server.Close()
	grant := r.k.NewGrant(space, Participant, "Helper", time.Hour)

	listed := asJSON(mcpCall(t, server.URL, grant, 1, "resources/list", nil))
	if !strings.Contains(listed, "skalet://skills/spaces/SKILL.md") || !strings.Contains(listed, "skalet://apps/test/skills/moves/SKILL.md") ||
		strings.Contains(listed, "other") {
		t.Fatal(listed)
	}
	if read := asJSON(mcpCall(t, server.URL, grant, 2, "resources/read", map[string]string{"uri": "skalet://apps/test/skills/moves/SKILL.md"})); !strings.Contains(read, "# Moves") {
		t.Fatal(read)
	}
	if read := asJSON(mcpCall(t, server.URL, grant, 3, "resources/read", map[string]string{"uri": "skalet://apps/other/skills/secret/SKILL.md"})); strings.Contains(read, "# Secret") || !strings.Contains(read, "error") {
		t.Fatal("another app's skill was read:", read)
	}
}
