package install

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// packageFolder is a folder holding a good package: its manifest, a page in a folder, and a program its owner runs.
func packageFolder(t *testing.T) string {
	t.Helper()
	source := t.TempDir()
	for _, f := range []struct {
		name, body string
		mode       os.FileMode
	}{{"skalet.json", goodManifest, 0o600}, {"web/index.html", "<!doctype html>", 0o600},
		{"bin/tool", "#!/bin/sh", 0o700}} {
		path := filepath.Join(source, filepath.FromSlash(f.name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f.body), f.mode); err != nil {
			t.Fatal(err)
		}
	}
	return source
}

// packed writes what Pack gave where Unpack reads a .tgz, as the launcher keeps an upload.
func packed(t *testing.T, data []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "upload.tgz")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// The packer and the unpacker agree: a folder packed is the .tgz Unpack takes, and unpacks to the same files, a
// program still its owner's to run; a .tgz goes as it is.
func TestAPackedFolderUnpacksAsTheFolderItWas(t *testing.T) {
	source := packageFolder(t)
	data, err := Pack(source)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "staged")
	m, err := Unpack(packed(t, data), dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "hello" {
		t.Fatal(m.ID)
	}
	for _, name := range []string{"skalet.json", "web/index.html", "bin/tool"} {
		want, _ := os.ReadFile(filepath.Join(source, filepath.FromSlash(name))) // #nosec G304 -- the test's own files
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))   // #nosec G304 -- the test's own files
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s came out as %q (%v)", name, got, err)
		}
	}
	if info, err := os.Stat(filepath.Join(dir, "bin", "tool")); err != nil ||
		(runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
		t.Fatalf("the program came out as %v (%v)", info, err)
	}
	tgz := tarball(t, good())
	same, err := Pack(tgz)
	if want, _ := os.ReadFile(tgz); err != nil || !bytes.Equal(same, want) { // #nosec G304 -- the test's own .tgz
		t.Fatalf("a .tgz wasn't sent as it is: %v", err)
	}
}

// What Unpack would refuse is refused as it is packed, a link never followed, and so is what isn't a package.
func TestPackRefusesWhatUnpackRefuses(t *testing.T) {
	if _, err := Pack(filepath.Join(t.TempDir(), "gone")); err == nil || !strings.Contains(err.Error(), "no package at") {
		t.Fatalf("a path with nothing there: %v", err)
	}
	if _, err := Pack(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no skalet.json at its top") {
		t.Fatalf("a folder with no manifest: %v", err)
	}
	reserved := packageFolder(t)
	if err := os.WriteFile(filepath.Join(reserved, "web", "aux.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(reserved); err == nil || !strings.Contains(err.Error(), "a name a system can't hold") {
		t.Fatalf("a name Windows can't hold: %v", err)
	}
	linked := packageFolder(t)
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("not the package's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(linked, "web", "secret")); err != nil {
		t.Skip("no symbolic links here")
	}
	if _, err := Pack(linked); err == nil || !strings.Contains(err.Error(), "the package holds a link") {
		t.Fatalf("a folder with a link: %v", err)
	}
}

func TestPackHoldsAPackageToItsLimits(t *testing.T) {
	source := packageFolder(t)
	for name, limits := range map[string]Limits{
		"too many entries":     {Entries: 3, FileBytes: 1 << 20, Total: 1 << 20, Tarball: 1 << 20, Path: 100, Depth: 5},
		"a file too big":       {Entries: 10, FileBytes: 64, Total: 1 << 20, Tarball: 1 << 20, Path: 100, Depth: 5},
		"too much in all":      {Entries: 10, FileBytes: 1 << 20, Total: 100, Tarball: 1 << 20, Path: 100, Depth: 5},
		"a path too long":      {Entries: 10, FileBytes: 1 << 20, Total: 1 << 20, Tarball: 1 << 20, Path: 8, Depth: 5},
		"too deep":             {Entries: 10, FileBytes: 1 << 20, Total: 1 << 20, Tarball: 1 << 20, Path: 100, Depth: 1},
		"a .tgz over its size": {Entries: 10, FileBytes: 1 << 20, Total: 1 << 20, Tarball: 64, Path: 100, Depth: 5},
	} {
		if _, err := pack(source, limits); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	tight := Limits{Entries: 10, FileBytes: 1 << 20, Total: 1 << 20, Tarball: 64, Path: 100, Depth: 5}
	if _, err := pack(tarball(t, good()), tight); err == nil || !strings.Contains(err.Error(), "at most 64 bytes") {
		t.Fatalf("a .tgz over its size: %v", err)
	}
	if _, err := pack(source, tight); err == nil || !strings.Contains(err.Error(), "at most 64 bytes") {
		t.Fatalf("a folder packed over its size: %v", err)
	}
}
