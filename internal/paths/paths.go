// Package paths finds Skalet's two folders and checks them. The data folder (~/.skalet) holds the apps and their data;
// the account folder, private to this user, holds the harnesses' sign-ins and each app's secrets, never in the data
// folder. It is Zirbel's accountDirectory and privateDirectory, named Skalet.
package paths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrNotPrivate refuses a folder that is a link, someone else's, or open to others.
var ErrNotPrivate = errors.New("skalet's account storage must be a private directory owned by this user")

func firstOf(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// DataDir is the data folder: the flag's, else SKALET_DATA, else ~/.skalet, as an absolute path.
func DataDir(flag string) (string, error) {
	dir := firstOf(flag, os.Getenv("SKALET_DATA"))
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("no home folder; pass --data or set SKALET_DATA: %w", err)
		}
		dir = filepath.Join(home, ".skalet")
	}
	return filepath.Abs(dir)
}

// AccountDir is the account folder: SKALET_ACCOUNT_DIR, else Skalet in the platform's per-user configuration folder.
// It must be absolute.
func AccountDir() (string, error) {
	if dir := os.Getenv("SKALET_ACCOUNT_DIR"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("SKALET_ACCOUNT_DIR must be an absolute path")
		}
		return filepath.Clean(dir), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	config := firstOf(os.Getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config"))
	switch runtime.GOOS {
	case "darwin":
		config = filepath.Join(home, "Library", "Application Support")
	case "windows":
		config = firstOf(os.Getenv("LOCALAPPDATA"), filepath.Join(home, "AppData", "Local"))
	}
	if !filepath.IsAbs(config) {
		return "", errors.New("the account folder needs an absolute configuration folder")
	}
	return filepath.Join(config, "Skalet"), nil
}

// Private makes a folder only this user may use, if it is missing, and refuses one that isn't a real folder, this
// user's, with no access for others.
func Private(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || !ownedByMe(info) || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return fmt.Errorf("%w: %s", ErrNotPrivate, dir)
	}
	return nil
}

// Folder makes a folder for Skalet's own use (0700), without the account folder's checks: a data folder on a Docker
// volume may be another user's.
func Folder(dir string) error { return os.MkdirAll(dir, 0o700) }

// Apart refuses a data folder and an account folder where one is the other or inside it, by their real paths.
func Apart(data, account string) error {
	realData, err := realPath(data)
	if err != nil {
		return err
	}
	realAccount, err := realPath(account)
	if err != nil {
		return err
	}
	if inside(realData, realAccount) || inside(realAccount, realData) {
		return errors.New("use separate folders for Skalet's data and its account storage")
	}
	return nil
}

// realPath resolves links in the longest part of the path that exists.
func realPath(path string) (string, error) {
	path = filepath.Clean(path)
	rest := ""
	for {
		real, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return filepath.Join(path, rest), nil
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = parent
	}
}

// inside reports whether path is folder or inside it.
func inside(folder, path string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

// Inside reports whether path is folder or inside it, as written: no links are resolved.
func Inside(folder, path string) bool { return inside(filepath.Clean(folder), filepath.Clean(path)) }
