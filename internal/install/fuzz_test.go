package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// tarStream is entries as tar writes them, before gzip.
func tarStream(f *testing.F, entries []entry) []byte {
	f.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		header := &tar.Header{Name: e.name, Typeflag: kind, Mode: 0o644 | e.mode, Linkname: e.link}
		if kind == tar.TypeReg {
			header.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(header); err != nil {
			f.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			f.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		f.Fatal(err)
	}
	return buf.Bytes()
}

// FuzzUnpackTarball holds the .tgz reader to its promises for whatever tar a package holds: it never panics; a package
// it refuses leaves nothing; one it takes is regular files and folders only, within the limits, inside its folder.
func FuzzUnpackTarball(f *testing.F) {
	good := []entry{{name: "package/skalet.json", body: goodManifest}, {name: "package/web/", kind: tar.TypeDir},
		{name: "package/web/index.html", body: "<!doctype html>"}}
	f.Add(tarStream(f, good))
	f.Add(tarStream(f, append(good, entry{name: "package/../escape", body: "x"})))
	f.Add(tarStream(f, append(good, entry{name: "package/link", kind: tar.TypeSymlink, link: "/etc/passwd"})))
	f.Add(tarStream(f, append(good, entry{name: "package/Web/INDEX.html", body: "again"})))
	f.Add(tarStream(f, append(good, entry{name: "package/bin/run", body: "#!/bin/sh", mode: 0o100})))
	f.Add(tarStream(f, []entry{{name: "elsewhere/skalet.json", body: goodManifest}}))
	limits := Limits{Entries: 16, FileBytes: 4096, Total: 16384, Tarball: 1 << 20, Path: 64, Depth: 4}
	f.Fuzz(func(t *testing.T, stream []byte) {
		root := t.TempDir()
		var packed bytes.Buffer
		gz := gzip.NewWriter(&packed)
		if _, err := gz.Write(stream); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(root, "app.tgz")
		if err := os.WriteFile(source, packed.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "staging")
		_, err := unpack(source, dir, limits)
		if left, _ := os.ReadDir(root); len(left) != 1 && err != nil || len(left) > 2 {
			t.Fatalf("unpacking left %d entries beside the package (%v)", len(left), err)
		}
		if err != nil {
			return
		}
		entries, total := 0, int64(0)
		walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || path == dir {
				return err
			}
			entries++
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() && !info.IsDir() {
				t.Fatalf("%s is %v, neither a file nor a folder", path, info.Mode())
			}
			if info.Mode().IsRegular() {
				total += info.Size()
			}
			return nil
		})
		if walkErr != nil {
			t.Fatal(walkErr)
		}
		if entries > limits.Entries || total > limits.Total {
			t.Fatalf("took %d entries of %d bytes, past the limits", entries, total)
		}
	})
}
