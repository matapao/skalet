//go:build first

package admin

import (
	"strings"
	"testing"
)

// The first variant's server has none of the inference part's tools or words, and no network setting to change.
func TestTheFirstVariantsServerHasOnlyItsOwnTools(t *testing.T) {
	list, err := listed()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if name, _ := item["name"].(string); strings.Contains(name, "endpoint") || strings.Contains(name, "inference") {
			t.Errorf("%s is listed", name)
		}
	}
	if strings.Contains(instructions(), "inference") {
		t.Error("the instructions speak of inference")
	}
	f := &fakeLauncher{answers: map[string]func(string) (int, string){}}
	a := session(t, f, call(1, "set_settings", `{"lan":true}`), call(2, "add_endpoint", `{"name":"x","url":"http://x"}`))
	for _, id := range []string{"1", "2"} {
		if body, isError := text(t, a[id]); !isError {
			t.Errorf("call %s went through: %s", id, body)
		}
	}
	if len(f.requests()) != 0 {
		t.Fatal("the launcher was asked")
	}
}
