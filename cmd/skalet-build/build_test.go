package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// What the build refuses before it runs anything: no command, an unknown variant, an unknown command, a target or a
// version outside what it builds.
func TestTheBuildRefusesWhatItDoesNotBuild(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "usage: skalet-build"},
		{[]string{"web", "-variant", "other"}, "unknown variant"},
		{[]string{"publish"}, "invalid build arguments"},
		{[]string{"web", "extra"}, "invalid build arguments"},
		{[]string{"binaries", "plan9/amd64"}, "invalid build target: plan9/amd64"},
		{[]string{"binaries", "linux/arm/5"}, "invalid build target: linux/arm/5"},
		{[]string{"web", "-no-such-flag"}, "flag provided but not defined"},
	} {
		err := build(c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("build(%q) = %v, want %q", c.args, err, c.want)
		}
	}
}

// A release version is a plain semantic version, checked before anything is built.
func TestABinaryWithABadVersionIsRefused(t *testing.T) {
	for _, version := range []string{"1.2", "v1.2.3", "1.2.3 -X evil=1", "1.2.3+build"} {
		t.Setenv("SKALET_VERSION", version)
		if _, err := binary("full", "linux/amd64"); err == nil || err.Error() != "invalid SKALET_VERSION" {
			t.Errorf("version %q: %v", version, err)
		}
	}
}

// The browser compiler is the pinned, standalone esbuild only: one that isn't there says how to install it, and a
// script in its place is refused.
func TestTheBrowserCompilerIsThePinnedNativeEsbuild(t *testing.T) {
	t.Setenv("ESBUILD", filepath.Join(t.TempDir(), "no-esbuild"))
	if _, err := browserCompiler(); err == nil || !strings.Contains(err.Error(), "go install github.com/evanw/esbuild/cmd/esbuild@v"+esbuildVersion) {
		t.Errorf("a missing compiler: %v", err)
	}
	if runtime.GOOS != "windows" {
		script := filepath.Join(t.TempDir(), "esbuild")
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho "+esbuildVersion+"\n"), 0o755); err != nil { // #nosec G306 -- an executable stand-in the test runs
			t.Fatal(err)
		}
		t.Setenv("ESBUILD", script)
		if _, err := browserCompiler(); err == nil || !strings.Contains(err.Error(), "native") {
			t.Errorf("a script in its place: %v", err)
		}
	}
	native, err := exec.LookPath("esbuild")
	if err != nil {
		t.Log("no esbuild on PATH: the accepted case isn't run here")
		return
	}
	t.Setenv("ESBUILD", native)
	got, err := browserCompiler()
	if err != nil {
		// Another version than the pinned one is refused by name.
		if !strings.Contains(err.Error(), "esbuild "+esbuildVersion+" is required") {
			t.Fatal(err)
		}
		return
	}
	if !filepath.IsAbs(got) {
		t.Errorf("the compiler's path isn't absolute: %s", got)
	}
}

// Two trees are the same when they list the same files, .gitkeep left out, with the same bytes.
func TestEmbeddedTreesCompareByNameAndBytes(t *testing.T) {
	write := func(dir, name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a, b := t.TempDir(), t.TempDir()
	for _, dir := range []string{a, b} {
		write(dir, "launcher/app.js", "one")
		write(dir, "launcher/app.css", "two")
	}
	write(a, "empty/.gitkeep", "")
	if err := sameTree(a, b); err != nil {
		t.Fatal("the same trees:", err)
	}
	names, err := listing(a)
	if err != nil || strings.Join(names, ",") != "launcher/app.css,launcher/app.js" {
		t.Fatalf("listing: %q %v", names, err)
	}
	write(b, "launcher/app.js", "changed")
	if err := sameTree(a, b); err == nil || err.Error() != "embedded asset differs: launcher/app.js" {
		t.Errorf("changed bytes: %v", err)
	}
	write(b, "launcher/extra.js", "more")
	if err := sameTree(a, b); err == nil || err.Error() != "browser asset lists differ" {
		t.Errorf("another file: %v", err)
	}
	if err := sameTree(a, filepath.Join(b, "missing")); err == nil {
		t.Error("a tree that isn't there compared as the same")
	}
}

// The browser suite's report: its count and failures, a report with no tests or no failure list being no report.
func TestTheBrowserReportIsReadStrictly(t *testing.T) {
	if err := testResult([]byte(`{"Tests":3,"Failures":[]}`)); err != nil {
		t.Errorf("a passing report: %v", err)
	}
	if err := testResult([]byte(`{"Tests":2,"Failures":["one failed","another"]}`)); err == nil ||
		err.Error() != "one failed\nanother" {
		t.Errorf("failures: %v", err)
	}
	for _, raw := range []string{`{"Tests":0,"Failures":[]}`, `{"Tests":3}`, `not json`, ``} {
		if err := testResult([]byte(raw)); err == nil || err.Error() != "invalid browser test report" {
			t.Errorf("%q: %v", raw, err)
		}
	}
}

// A copied file keeps its bytes and gets the mode asked for, its folder made.
func TestCopyFileMakesItsFolder(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "from")
	if err := os.WriteFile(from, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(dir, "a", "b", "to")
	if err := copyFile(from, to, 0o640); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(to) // #nosec G304 -- the test's own file
	if err != nil || string(data) != "payload" {
		t.Fatalf("%q %v", data, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(to)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o640 {
			t.Errorf("mode %v", info.Mode().Perm())
		}
	}
	if err := copyFile(filepath.Join(dir, "missing"), to, 0o600); err == nil {
		t.Error("a missing source copied")
	}
}

// An installer's templates are filled inside its own folder; after a step fails, the next ones do nothing.
func TestAPackageBuildFillsItsTemplatesInsideItsFolder(t *testing.T) {
	stage := t.TempDir()
	t.Chdir(filepath.Join("..", ".."))
	b := &packageBuild{dir: stage}
	control := b.path("deb", "DEBIAN", "control")
	b.template("deb-control", control, 0o644, "@VERSION@", "1.2.3", "@ARCH@", "arm64")
	if b.err != nil {
		t.Fatal(b.err)
	}
	text, err := os.ReadFile(control) // #nosec G304 -- the test's own staging folder
	if err != nil || !strings.Contains(string(text), "Version: 1.2.3\n") || !strings.Contains(string(text), "Architecture: arm64\n") {
		t.Fatalf("%q %v", text, err)
	}
	b.template("no-such-template", b.path("x"), 0o644)
	if b.err == nil {
		t.Fatal("a missing template filled")
	}
	failed := b.err
	b.copy("LICENSE", b.path("LICENSE"), 0o644)
	b.exec("no-such-program")
	if !errors.Is(b.err, failed) {
		t.Errorf("a step after a failure ran: %v", b.err)
	}
	if _, err := os.Stat(b.path("LICENSE")); err == nil {
		t.Error("a copy after a failure was made")
	}
}
