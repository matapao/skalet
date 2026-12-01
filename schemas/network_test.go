//go:build !first

package schemas

import "testing"

// A build that carries the network and inference parts has their schemas, and their fields in the shared ones.
func TestThePartsSchemasAreThere(t *testing.T) {
	cases := []struct {
		schema, value string
		ok            bool
	}{
		{"settings-update", `{"lan":true}`, true},
		{"settings-update", `{"lan":"yes"}`, false},
		{"network", `{"lan":false}`, true},
		{"network", `{"lan":false,"door":4101}`, false},
		{"start", `{"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","door":null,"pid":12,"data":"/d"}`, true},
		{"start", `{"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","door":"http://10.0.0.2:4101","pid":12,` +
			`"data":"/d"}`, true},
		{"start", `{"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","door":"https://x/y","pid":12,"data":"/d"}`,
			false},
		{"inference-endpoint", `{}`, false},
	}
	for _, c := range cases {
		_, err := Parse(c.schema, []byte(c.value))
		if (err == nil) != c.ok {
			t.Errorf("%s %s: ok %v, got %v", c.schema, c.value, c.ok, err)
		}
	}
}
