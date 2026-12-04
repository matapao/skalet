package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The repository holds no Node project and runs no script outside browser assets: JavaScript and TypeScript only where
// a browser executes them, no package manager's files or folders anywhere, and the folders tools keep for themselves
// left out.
func TestTheBoundaryKeepsScriptsToBrowserAssets(t *testing.T) {
	put := func(root, name string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	allowed := []string{
		"main.go", "web/launcher/app.ts", "internal/webui/dist/launcher/app.js", "examples/hello/web/page.js",
		"internal/front/frame-bootstrap.js", "bin/tool.js", ".git/hooks/x.js", ".claude/x.ts", ".skalet/x.js",
	}
	root := t.TempDir()
	for _, name := range allowed {
		put(root, name)
	}
	t.Chdir(root)
	if err := boundary(); err != nil {
		t.Fatal("browser assets and tools' own folders:", err)
	}
	for name, want := range map[string]string{
		"internal/server/x.ts":   "JavaScript or TypeScript outside browser assets",
		"scripts/build.mjs":      "JavaScript or TypeScript outside browser assets",
		"examples/hello/main.js": "JavaScript or TypeScript outside browser assets",
		"package.json":           "unexpected Node manifest",
		"web/pnpm-lock.yaml":     "unexpected Node manifest",
		"web/node_modules/a/b":   "unexpected package manager directory",
	} {
		other := t.TempDir()
		put(other, name)
		t.Chdir(other)
		if err := boundary(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
}
