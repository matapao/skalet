//go:build !first

package inference

import (
	_ "embed"
	"encoding/json"
	"html/template"
)

//go:embed panel.gohtml
var panelSource string

var panel = template.Must(template.New("inference").Funcs(template.FuncMap{"options": modelOptions}).Parse(panelSource))

type option struct {
	Value, Label                 string
	Selected, Default, Supported bool
}

func modelOptions(id string, endpoints []Endpoint, current runtimeChoices) []option {
	allowed := map[Choice]bool{}
	for _, g := range current.Allowed {
		allowed[Choice{g.Provider, g.Model}] = true
	}
	var result []option
	for _, e := range endpoints {
		if !runtimeFormats[id](e.Formats) {
			continue
		}
		for _, m := range e.Models {
			c := Choice{e.ID, m.ID}
			value, _ := json.Marshal(c)
			result = append(result, option{Value: string(value), Label: m.ID + " · " + e.Name, Selected: allowed[c], Default: current.Default != nil && current.Default.Provider == e.ID && current.Default.Model == m.ID, Supported: Supported(id, m.ID)})
		}
	}
	return result
}
