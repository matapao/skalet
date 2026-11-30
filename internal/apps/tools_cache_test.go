package apps

import (
	"os"
	"path/filepath"
	"testing"

	"skalet.app/skalet/internal/manifest"
)

// An installed version's tool schemas are read and compiled once, and its calls check against what was compiled; an
// install in the same folder (a new manifest) reads them again, and a name the app doesn't declare is kept nowhere.
func TestAToolsSchemaIsCompiledOncePerInstalledVersion(t *testing.T) {
	dir := t.TempDir()
	schema := filepath.Join(dir, "add.json")
	write := func(text string) {
		if err := os.WriteFile(schema, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"type":"object","properties":{"text":{"type":"string"}}}`)
	declared := func() *manifest.Manifest {
		return &manifest.Manifest{Tools: &manifest.Tools{Listener: "main", Path: "/.tools",
			List: []manifest.Tool{{Name: "add", Description: "Adds.", Input: "add.json"}}}}
	}
	first := &App{Manifest: declared(), Dir: dir}
	_, compiled, input, ok := first.tool("add")
	if !ok || compiled == nil {
		t.Fatal("the tool wasn't read")
	}
	write(`{"type":"object","properties":{"text":{"type":"integer"}}}`) // what no install does: kept as compiled
	_, again, inputAgain, ok := first.tool("add")
	if !ok || again != compiled || string(inputAgain) != string(input) {
		t.Fatal("the schema was read again for the same installed version")
	}
	if views := first.ToolViews(); len(views) != 1 || string(views[0].Input) != string(input) {
		t.Fatalf("views: %+v", views)
	}
	if _, _, _, ok := first.tool("missing"); ok {
		t.Fatal("a tool the app doesn't declare")
	}
	reinstalled := &App{Manifest: declared(), Dir: dir}
	_, fresh, _, ok := reinstalled.tool("add")
	if !ok || fresh == compiled {
		t.Fatal("a new install in the same folder kept the earlier schema")
	}
	toolSchemas.Lock()
	versions := len(toolSchemas.versions)
	_, stale := toolSchemas.versions[toolVersion{manifest: first.Manifest, dir: dir}]
	toolSchemas.Unlock()
	if stale || versions > toolVersionsKept {
		t.Fatalf("the earlier install's schemas are still kept (%d versions)", versions)
	}
}
