package sharedstate

import (
	"bytes"
	"encoding/json"
	"testing"

	"skalet.app/skalet/internal/spaces/rules"
)

// FuzzAct holds shared-state-v1 to its bounds for whatever a space is opened with and a participant sends: it never
// panics; a value it takes is that value's compact JSON within stateChars, under its sender's id; one it refuses
// changes nothing; and the state is always one JSON object.
func FuzzAct(f *testing.F) {
	f.Add([]byte(`{}`), []byte(`{ "z": 1, "a": [true, null] }`))
	f.Add([]byte(`{"stateChars":10}`), []byte(`"0123456789"`))
	f.Add([]byte(`null`), []byte(`[[[[[[[[[[]]]]]]]]]]`))
	f.Add([]byte(``), []byte(`{"k":1e400}`))
	f.Add([]byte(`{"stateChars":0}`), []byte(`1`))
	f.Fuzz(func(t *testing.T, config, action []byte) {
		r, err := New(config)
		if err != nil {
			return
		}
		r.Join(rules.Member{ID: "a", N: 1})
		r.Join(rules.Member{ID: "b", N: 2})
		if out := r.Act("a", json.RawMessage(`1`)); out.Reject != nil {
			t.Fatalf("refused a small value: %v", out.Reject)
		}
		before := string(r.Snapshot())
		out := r.Act("b", action)
		after := r.Snapshot()
		var values map[string]json.RawMessage
		if err := json.Unmarshal(after, &values); err != nil {
			t.Fatalf("the state %q is not a JSON object: %v", after, err)
		}
		if out.Reject != nil {
			if string(after) != before {
				t.Fatalf("a refused action changed the state from %s to %s", before, after)
			}
			return
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, action); err != nil {
			t.Fatalf("took %q, which isn't JSON", action)
		}
		if !bytes.Equal(values["b"], compact.Bytes()) {
			t.Fatalf("took %q as %q", action, values["b"])
		}
		if own, ok := r.(*state); !ok || length(compact.String()) > own.limit {
			t.Fatalf("took %d UTF-16 units, over stateChars", length(compact.String()))
		}
	})
}
