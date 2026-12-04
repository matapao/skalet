package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"skalet.app/skalet/internal/manifest"
)

// Pack is the package at source as an upload carries it to the launcher, the .tgz the launcher's Add an app sends: a
// .tgz file as it is, or a folder packed as npm pack writes one, every entry under package/, with Unpack's checks:
// regular files and folders only, a link refused and never followed, clean relative names, within Default. A package
// that Skalet's own user can't read, in the person's home, reaches it this way.
func Pack(source string) ([]byte, error) { return pack(source, Default) }

func pack(source string, limits Limits) ([]byte, error) {
	info, err := os.Stat(source)
	if err != nil {
		return nil, fmt.Errorf("no package at %s", source)
	}
	switch {
	case info.IsDir():
		return packFolder(source, limits)
	case info.Mode().IsRegular():
		return readTarball(source, limits)
	}
	return nil, errors.New("a package is a folder or a .tgz file")
}

// readTarball is a .tgz package's bytes, as they are: the launcher checks what it holds as it unpacks it.
func readTarball(source string, limits Limits) ([]byte, error) {
	handle, err := os.Open(source) // #nosec G304 -- the package the owner named
	if err != nil {
		return nil, err
	}
	defer func() { _ = handle.Close() }()
	data, err := io.ReadAll(io.LimitReader(handle, limits.Tarball+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limits.Tarball {
		return nil, fmt.Errorf("a .tgz package must be at most %d bytes", limits.Tarball)
	}
	return data, nil
}

// packFolder packs a folder with skalet.json at its top, each entry counted and named as Unpack holds a package to,
// into a .tgz within limits.Tarball.
func packFolder(source string, limits Limits) ([]byte, error) {
	if _, err := os.Lstat(filepath.Join(source, manifest.File)); err != nil {
		return nil, errors.New("the package has no skalet.json at its top")
	}
	var out bytes.Buffer
	zipped := gzip.NewWriter(&bounded{w: &out, left: limits.Tarball})
	archive := tar.NewWriter(zipped)
	counted := &unpacking{limits: limits, seen: map[string]bool{}}
	err := walkFolder(source, func(name string) error {
		if err := counted.claim(name); err != nil {
			return err
		}
		return archive.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "package/" + name + "/", Mode: 0o755})
	}, func(name string, info fs.FileInfo, content io.Reader) error {
		if err := counted.admit(name, info.Size()); err != nil {
			return err
		}
		mode := int64(0o644)
		if info.Mode().Perm()&0o100 != 0 {
			mode = 0o755
		}
		header := &tar.Header{Typeflag: tar.TypeReg, Name: "package/" + name, Mode: mode, Size: info.Size(),
			ModTime: info.ModTime()}
		if err := archive.WriteHeader(header); err != nil {
			return err
		}
		written, err := io.Copy(archive, io.LimitReader(content, info.Size()+1))
		if errors.Is(err, tar.ErrWriteTooLong) || (err == nil && written != info.Size()) {
			return fmt.Errorf("%q changed while it was read", name)
		}
		return err
	})
	if err == nil {
		err = archive.Close()
	}
	if err == nil {
		err = zipped.Close()
	}
	if errors.Is(err, errTooLarge) {
		return nil, fmt.Errorf("a .tgz package must be at most %d bytes", limits.Tarball)
	}
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// errTooLarge is a packed folder's .tgz grown past the limit.
var errTooLarge = errors.New("the package's .tgz is too large")

// bounded is a writer that fails once more than left bytes would be written to it.
type bounded struct {
	w    io.Writer
	left int64
}

func (b *bounded) Write(p []byte) (int, error) {
	if int64(len(p)) > b.left {
		return 0, errTooLarge
	}
	b.left -= int64(len(p))
	return b.w.Write(p)
}
