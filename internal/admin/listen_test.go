package admin

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// listening are the calls by which Go code opens a port or a socket that others connect to.
var listening = map[string]map[string]bool{
	"net":  {"Listen": true, "ListenTCP": true, "ListenUDP": true, "ListenUnix": true, "ListenUnixgram": true, "ListenPacket": true, "ListenIP": true, "ListenMulticastUDP": true, "FileListener": true},
	"http": {"ListenAndServe": true, "ListenAndServeTLS": true, "Serve": true, "ServeTLS": true},
}

// Skalet's MCP server is an owner surface on stdio: nothing in it, or in the command that runs it, listens.
func TestItNeverListens(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, filepath.Join("..", "..", "cmd", "skalet", "mcp.go"))
	checked := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		ast.Inspect(parsed, func(n ast.Node) bool {
			selector, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := selector.X.(*ast.Ident); ok && listening[pkg.Name][selector.Sel.Name] {
				t.Errorf("%s calls %s.%s", file, pkg.Name, selector.Sel.Name)
			}
			if selector.Sel.Name == "ListenAndServe" || selector.Sel.Name == "Listen" {
				t.Errorf("%s calls a %s method", file, selector.Sel.Name)
			}
			return true
		})
	}
	if checked < 4 {
		t.Fatalf("%d files checked", checked)
	}
}
