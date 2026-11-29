package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const goodManifest = `{"manifest":"app.v0","id":"hello","name":"Hello","version":"1.0.0","description":"A test app.",
"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}}}`

type entry struct {
	name, body, link string
	kind             byte
	mode             int64
}

func tarball(t *testing.T, entries []entry) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		header := &tar.Header{Name: e.name, Typeflag: kind, Mode: mode, Size: int64(len(e.body)), Linkname: e.link}
		if kind != tar.TypeReg {
			header.Size = 0
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if kind == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "app.tgz")
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func good() []entry {
	return []entry{{name: "package/skalet.json", body: goodManifest}, {name: "package/web/index.html", body: "<!doctype html>"},
		{name: "package/bin/tool", body: "#!/bin/sh", mode: 0o755}}
}

func TestATarballUnpacks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "staged")
	m, err := Unpack(tarball(t, good()), dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "hello" {
		t.Fatal(m.ID)
	}
	info, err := os.Stat(filepath.Join(dir, "bin", "tool"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("an executable came out as %v", info.Mode().Perm())
	}
}

func TestHostileTarballsAreRefusedAndLeaveNothing(t *testing.T) {
	cases := map[string][]entry{
		"a symbolic link":     {{name: "package/link", kind: tar.TypeSymlink, link: "/etc/passwd"}},
		"a hard link":         {{name: "package/hard", kind: tar.TypeLink, link: "package/skalet.json"}},
		"a device":            {{name: "package/dev", kind: tar.TypeChar}},
		"a FIFO":              {{name: "package/fifo", kind: tar.TypeFifo}},
		"a path out":          {{name: "package/../evil.sh", body: "x"}},
		"an absolute path":    {{name: "/etc/evil", body: "x"}},
		"outside package/":    {{name: "other/x", body: "x"}},
		"a backslash":         {{name: "package/a\\b", body: "x"}},
		"a drive letter":      {{name: "package/C:x", body: "x"}},
		"a Windows device":    {{name: "package/con.txt", body: "x"}},
		"twice":               {{name: "package/web/index.html", body: "again"}},
		"names folded":        {{name: "package/WEB/INDEX.HTML", body: "x"}},
		"an unclean path":     {{name: "package/web//x", body: "x"}},
		"a trailing dot name": {{name: "package/web/x.", body: "x"}},
	}
	for name, extra := range cases {
		dir := filepath.Join(t.TempDir(), "staged")
		if _, err := Unpack(tarball(t, append(good(), extra...)), dir); err == nil {
			t.Errorf("%s passed", name)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s left its staging folder", name)
		}
	}
}

func TestLimits(t *testing.T) {
	small := Limits{Entries: 3, FileBytes: 64, Total: 200, Tarball: 1 << 20, Path: 30, Depth: 3}
	cases := map[string][]entry{
		"too many entries": append(good(), entry{name: "package/web/a", body: "x"}),
		"a file too big":   {{name: "package/skalet.json", body: strings.Repeat(" ", 100)}},
		"a path too long":  {{name: "package/" + strings.Repeat("a", 31), body: "x"}},
		"too deep":         {{name: "package/a/b/c/d", body: "x"}},
	}
	for name, entries := range cases {
		if _, err := unpack(tarball(t, entries), filepath.Join(t.TempDir(), "s"), small); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	// A gzip that inflates far past what the package may hold stops at the limit.
	bomb := tarball(t, []entry{{name: "package/zeros", body: strings.Repeat("\x00", 4096)}})
	tight := Limits{Entries: 10, FileBytes: 1 << 20, Total: 1024, Tarball: 1 << 20, Path: 100, Depth: 5}
	if _, err := unpack(bomb, filepath.Join(t.TempDir(), "s"), tight); err == nil {
		t.Error("a package over its unpacked size passed")
	}
}

func TestAFolderUnpacksAndItsLinksAreRefused(t *testing.T) {
	source := t.TempDir()
	write := func(name, body string, mode os.FileMode) {
		path := filepath.Join(source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("skalet.json", goodManifest, 0o600)
	write("web/index.html", "<!doctype html>", 0o600)
	if _, err := Unpack(source, filepath.Join(t.TempDir(), "staged")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(source, "web", "hosts")); err != nil {
		t.Skip("no symbolic links here")
	}
	if _, err := Unpack(source, filepath.Join(t.TempDir(), "staged")); err == nil {
		t.Fatal("a folder with a link passed")
	}
}

func TestAPackageWithoutAValidManifestIsRefused(t *testing.T) {
	entries := []entry{{name: "package/web/index.html", body: "<!doctype html>"}}
	if _, err := Unpack(tarball(t, entries), filepath.Join(t.TempDir(), "s")); err == nil {
		t.Fatal("a package without skalet.json passed")
	}
	entries = append(entries, entry{name: "package/skalet.json", body: strings.Replace(goodManifest, `"web"`, `"site"`, 1)})
	if _, err := Unpack(tarball(t, entries), filepath.Join(t.TempDir(), "s")); err == nil {
		t.Fatal("a manifest naming a missing folder passed")
	}
}
