package main

import (
	"bytes"
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/server"
	"skalet.app/skalet/internal/version"
)

// skalet version says the version alone on its first line, as programs read it, then the build's variant.
func TestVersionNamesTheVariant(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"version"}, &out, &errs); code != 0 {
		t.Fatal(code, errs.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || lines[0] != version.Version || lines[1] != "variant: "+server.Variant {
		t.Fatalf("%q", out.String())
	}
}

// The first variant's binary is built without the network's and inference's code: neither package is among its
// dependencies, while the full variant's has both.
func TestTheFirstVariantIsBuiltWithoutTheLeftOutParts(t *testing.T) {
	if testing.Short() {
		t.Skip("lists the command's dependencies with the go command")
	}
	deps := func(tags ...string) []string {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		args := append([]string{"list", "-deps"}, tags...)
		// The go command that runs these tests, on this package; nothing from outside.
		out, err := exec.CommandContext(ctx, "go", append(args, ".")...).Output() // #nosec G204 -- fixed arguments
		if err != nil {
			t.Fatal(err)
		}
		return strings.Fields(string(out))
	}
	left := []string{"skalet.app/skalet/internal/door", "skalet.app/skalet/internal/inference"}
	first, full := deps("-tags", "first"), deps()
	for _, pkg := range left {
		if slices.Contains(first, pkg) {
			t.Errorf("the first variant is built with %s", pkg)
		}
		if !slices.Contains(full, pkg) {
			t.Errorf("the full variant is built without %s", pkg)
		}
	}
}
