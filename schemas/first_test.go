//go:build first

package schemas

import (
	"strings"
	"testing"
)

// The first variant carries none of the network's or inference's contracts: their schemas are unknown, and the
// shared ones have none of their fields.
func TestTheFirstVariantHasNoneOfTheLeftOutParts(t *testing.T) {
	for _, name := range []string{"network", "inference", "inference-endpoint", "inference-endpoint-update",
		"inference-app"} {
		if err := Check(name, map[string]any{}); err == nil || !strings.Contains(err.Error(), "unknown schema") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for schema, value := range map[string]string{
		"settings-update": `{"lan":true}`,
		"start":           `{"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","door":null,"pid":12,"data":"/d"}`,
	} {
		if _, err := Parse(schema, []byte(value)); err == nil {
			t.Errorf("%s took %s", schema, value)
		}
	}
}
