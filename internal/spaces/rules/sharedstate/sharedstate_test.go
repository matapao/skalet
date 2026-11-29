package sharedstate

import (
	"encoding/json"
	"strings"
	"testing"

	"skalet.app/skalet/internal/spaces/rules"
)

// A value keeps its key order, and a value past the bounds is refused.
func TestKeyOrderAndBounds(t *testing.T) {
	r, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Join(rules.Member{ID: "b"})
	if out := r.Act("b", json.RawMessage(`{ "z": 1, "a": [true, null] }`)); out.Reject != nil {
		t.Fatal(out.Reject)
	}
	if out := r.Act("a", json.RawMessage(`"second"`)); out.Reject != nil {
		t.Fatal(out.Reject)
	}
	if !r.Tick(0) || r.Tick(0) {
		t.Fatal("a change publishes once, on the next tick")
	}
	if got := string(r.Snapshot()); got != `{"b":{"z":1,"a":[true,null]},"a":"second"}` {
		t.Fatal(got)
	}
	deep := strings.Repeat("[", 10) + strings.Repeat("]", 10)
	for _, bad := range []string{deep, `"` + strings.Repeat("x", 2049) + `"`, `{"` + strings.Repeat("k", 129) + `":1}`,
		"[" + strings.Repeat("0,", 300) + "0]", `{"a":` + `"` + strings.Repeat("x", 2000) + `","b":"` + strings.Repeat("x", 2100) + `"}`} {
		if out := r.Act("a", json.RawMessage(bad)); out.Reject == nil || out.Reject.Code != "invalid-action" {
			t.Errorf("%.40s… passed", bad)
		}
	}
	r.Leave("b")
	if got := string(r.Snapshot()); got != `{"a":"second"}` {
		t.Fatal(got)
	}
}

func TestStateCharsIsTheSpacesOwn(t *testing.T) {
	r, err := New(json.RawMessage(`{"stateChars":10}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := r.Act("a", json.RawMessage(`"0123456789"`)); out.Reject == nil {
		t.Fatal("a value over stateChars passed")
	}
	if _, err := New(json.RawMessage(`{"stateChars":0}`)); err == nil {
		t.Fatal("stateChars 0 passed")
	}
	if _, err := New(json.RawMessage(`{"other":1}`)); err == nil {
		t.Fatal("an unknown config field passed")
	}
}

func TestTheStateIsInJoinOrderNotTheOrderOfFirstValues(t *testing.T) {
	r, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Join(rules.Member{ID: "first"})
	r.Join(rules.Member{ID: "second"})
	r.Join(rules.Member{ID: "silent"})
	for _, id := range []string{"second", "first"} {
		if out := r.Act(id, json.RawMessage(`"`+id+`"`)); out.Reject != nil {
			t.Fatal(out.Reject)
		}
	}
	if got := string(r.Snapshot()); got != `{"first":"first","second":"second"}` {
		t.Fatal(got)
	}
	r.Leave("first")
	r.Join(rules.Member{ID: "first"}) // again: a new place, at the end
	_ = r.Act("first", json.RawMessage(`1`))
	if got := string(r.Snapshot()); got != `{"second":"second","first":1}` {
		t.Fatal(got)
	}
}
