package skills

import (
	"strings"
	"testing"
)

func TestTheSpacesSkillIsServedToAgents(t *testing.T) {
	found := map[string]string{}
	for _, guide := range Guides() {
		if guide.Description == "" || !strings.HasPrefix(guide.URI, "skalet://skills/spaces/") {
			t.Errorf("%s says nothing of itself", guide.URI)
		}
		found[guide.Name] = guide.Text
	}
	if !strings.Contains(found["SKILL"], "name: skalet-spaces") || !strings.Contains(found["SKILL"], `"basedOn"`) ||
		!strings.Contains(found["rules"], "rules.provide") {
		t.Fatalf("the skill's files: %v", len(found))
	}
}
