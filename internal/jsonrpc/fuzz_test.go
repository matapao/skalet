package jsonrpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

// FuzzParse holds Parse to JSON-RPC 2.0 for whatever a connection sends: it never panics; a message it takes says
// "2.0", has a method, a result or an error, and an id that is a number or a string; and the answer Skalet would send
// to it is a message Parse takes again, with the same id.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"space.hello","params":{"protocol":1}}`,
		`{"jsonrpc":"2.0","method":"space.act","params":{"seq":1,"action":{}}}`,
		`{"jsonrpc":"2.0","id":"a","result":null}`,
		`{"jsonrpc":"2.0","id":-7,"error":{"code":-32010,"message":"No.","data":{"code":"protocol"}}}`,
		`{"jsonrpc":"2.0","id":null,"method":"x"}`,
		`{"jsonrpc":"1.0","method":"x"}`,
		`{"jsonrpc":"2.0","id":1,"method":"x"} {"jsonrpc":"2.0"}`,
		`[{"jsonrpc":"2.0","method":"x"}]`,
		``,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := Parse(data)
		if err != nil {
			if _, ok := errors.AsType[*Error](err); !ok {
				t.Fatalf("an error that isn't JSON-RPC's: %v", err)
			}
			if m != nil {
				t.Fatal("a message and an error")
			}
			return
		}
		if m.JSONRPC != "2.0" || (m.Method == "" && m.Result == nil && m.Error == nil) {
			t.Fatalf("took %q", data)
		}
		if len(m.ID) > 0 {
			var id any
			if json.Unmarshal(m.ID, &id) != nil {
				t.Fatalf("an id that isn't JSON: %q", m.ID)
			}
			switch id.(type) {
			case string, float64:
			default:
				t.Fatalf("an id that is neither a number nor a string: %q", m.ID)
			}
		}
		if !m.IsRequest() {
			return
		}
		for _, answer := range [][]byte{Result(m.ID, nil), Failure(m.ID, Fail("protocol", "No."))} {
			back, err := Parse(answer)
			if err != nil {
				t.Fatalf("Skalet's answer %q doesn't parse: %v", answer, err)
			}
			if !bytes.Equal(compact(t, back.ID), compact(t, m.ID)) {
				t.Fatalf("answered %q to %q", back.ID, m.ID)
			}
		}
	})
}

func compact(t *testing.T, raw json.RawMessage) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
