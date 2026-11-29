package manifest

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

// A tool's name, its description and its annotations are held by the schema; the reserved names, the count and a name
// given twice by Skalet.
func TestAToolsNameAndDeclarationAreHeldWhenTheManifestIsRead(t *testing.T) {
	tool := func(fields string) []byte {
		return notes(`,"tools":{"listener":"main","path":"/.tools","list":[{` + fields + `}]}`)
	}
	refused := map[string][]byte{
		"a name in capitals":          tool(`"name":"Add","description":"A.","input":"a.json"`),
		"a name with a dash":          tool(`"name":"add-note","description":"A.","input":"a.json"`),
		"a name starting with _":      tool(`"name":"_add","description":"A.","input":"a.json"`),
		"a name over 63 characters":   tool(`"name":"` + "a" + strings.Repeat("b", 63) + `","description":"A.","input":"a.json"`),
		"no description":              tool(`"name":"add","input":"a.json"`),
		"an empty description":        tool(`"name":"add","description":"","input":"a.json"`),
		"a description over 1024":     tool(`"name":"add","description":"` + strings.Repeat("x", 1025) + `","input":"a.json"`),
		"no input":                    tool(`"name":"add","description":"A."`),
		"an input out of the package": tool(`"name":"add","description":"A.","input":"../a.json"`),
		"an annotation MCP hasn't":    tool(`"name":"add","description":"A.","input":"a.json","annotations":{"openWorldHint":true}`),
		"a field a tool hasn't":       tool(`"name":"add","description":"A.","input":"a.json","handler":"x"`),
	}
	for _, reserved := range reservedTools {
		refused["the reserved name "+reserved] = tool(`"name":"` + reserved + `","description":"A.","input":"a.json"`)
	}
	twice := `{"name":"add","description":"A.","input":"a.json"}`
	refused["a name given twice"] = notes(`,"tools":{"listener":"main","path":"/.tools","list":[` + twice + `,` + twice + `]}`)
	many := []string{}
	for i := range maxTools + 1 {
		many = append(many, fmt.Sprintf(`{"name":"t%d","description":"T.","input":"t.json"}`, i))
	}
	refused["more tools than an app declares"] = notes(`,"tools":{"listener":"main","path":"/.tools","list":[` +
		strings.Join(many, ",") + `]}`)
	for name, data := range refused {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if _, err := Parse(tool(`"name":"` + "a" + strings.Repeat("b", 62) + `","description":"A.","input":"a.json"`)); err != nil {
		t.Errorf("a name of 63 characters, which with an app's id stays within MCP's 128: %v", err)
	}
}

// Each tool's input is a JSON Schema of an object in the package, within its limit, that Skalet's validator compiles;
// Tool reads it back for a call, and gives nothing for a name the app hasn't.
func TestAToolsInputIsHeldAgainstThePackageAndReadForACall(t *testing.T) {
	cases := map[string]func(pkg fstest.MapFS){
		"no input file":     func(pkg fstest.MapFS) { delete(pkg, "tools/add_note.json") },
		"an input not JSON": func(pkg fstest.MapFS) { pkg["tools/add_note.json"] = &fstest.MapFile{Data: []byte("{")} },
		"an input of a string": func(pkg fstest.MapFS) {
			pkg["tools/add_note.json"] = &fstest.MapFile{Data: []byte(`{"type":"string"}`)}
		},
		"an input of no type": func(pkg fstest.MapFS) { pkg["tools/add_note.json"] = &fstest.MapFile{Data: []byte(`{}`)} },
		"a keyword Skalet's validator hasn't": func(pkg fstest.MapFS) {
			pkg["tools/add_note.json"] = &fstest.MapFile{Data: []byte(`{"type":"object","if":{"type":"object"}}`)}
		},
		"an input over its limit": func(pkg fstest.MapFS) {
			pkg["tools/add_note.json"] = &fstest.MapFile{Data: []byte(`{"type":"object","description":"` +
				strings.Repeat("x", toolInputBytes) + `"}`)}
		},
		"an input that is a folder": func(pkg fstest.MapFS) {
			delete(pkg, "tools/add_note.json")
			pkg["tools/add_note.json/x"] = &fstest.MapFile{Data: []byte("{}")}
		},
	}
	for name, change := range cases {
		m, pkg := published(t)
		change(pkg)
		if err := m.Check(pkg); err == nil || !strings.Contains(err.Error(), "add_note") {
			t.Errorf("%s: %v", name, err)
		}
	}
	m, pkg := published(t)
	tool, schema, data, ok := m.Tool(pkg, "add_note")
	if !ok || tool.Description != "Add a note." || !strings.Contains(string(data), `"required":["text"]`) {
		t.Fatalf("%+v %s %v", tool, data, ok)
	}
	if schema.Validate(map[string]any{"text": "milk"}) != nil || schema.Validate(map[string]any{"text": 7}) == nil ||
		schema.Validate(map[string]any{"text": "milk", "more": true}) == nil {
		t.Fatal("the input schema isn't the one read")
	}
	if listed, _, _, ok := m.Tool(pkg, "list_notes"); !ok || listed.Annotations == nil || !listed.Annotations.ReadOnlyHint {
		t.Fatalf("%+v", listed)
	}
	if _, _, _, ok := m.Tool(pkg, "remove_note"); ok {
		t.Fatal("a tool it hasn't")
	}
	if _, _, _, ok := (&Manifest{}).Tool(pkg, "add_note"); ok {
		t.Fatal("an app with no tools")
	}
}
