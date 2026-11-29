package install

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// fromTarball unpacks an npm-pack .tgz: every entry under package/, regular files and folders only. Gunzip's output is
// counted, so a small file that inflates past the limits stops there.
func (u *unpacking) fromTarball(source string) error {
	handle, err := os.Open(source) // #nosec G304 -- the package the owner named
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	if info, err := handle.Stat(); err != nil || info.Size() > u.limits.Tarball {
		return fmt.Errorf("a .tgz package must be at most %d bytes", u.limits.Tarball)
	}
	unzipped, err := gzip.NewReader(io.LimitReader(handle, u.limits.Tarball+1))
	if err != nil {
		return errors.New("the package is not a .tgz file")
	}
	defer func() { _ = unzipped.Close() }()
	// Headers take 512 bytes and more: what the entries may hold, and room for theirs.
	reader := tar.NewReader(&capped{r: unzipped, left: u.limits.Total + int64(u.limits.Entries)*2048, limits: u.limits})
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the package's .tgz is damaged: %w", err)
		}
		name, ok := strings.CutPrefix(header.Name, "package/")
		if !ok {
			return fmt.Errorf("the package holds %q outside package/, as npm pack never writes", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeXGlobalHeader:
			continue // a pax global header, as git archive writes one: no entry
		case tar.TypeDir:
			if name = strings.TrimSuffix(name, "/"); name != "" {
				if err := u.folder(name); err != nil {
					return err
				}
			}
		case tar.TypeReg:
			if err := u.file(name, header.Mode&0o100 != 0, header.Size, reader); err != nil {
				return err
			}
		default:
			return fmt.Errorf("the package holds %q, a link or a special file", header.Name)
		}
	}
}

// capped is a reader that fails once it has given more than left bytes.
type capped struct {
	r      io.Reader
	left   int64
	limits Limits
}

func (c *capped) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, fmt.Errorf("the package is over %d bytes unpacked", c.limits.Total)
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}
