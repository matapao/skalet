// Package files writes Skalet's own records so a crash never leaves half a file: each write goes to a temporary file
// beside the target, is synced, and replaces the target in one rename.
package files

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// WriteAtomic replaces path with data, mode 0600.
func WriteAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }() // #nosec G703 -- the temporary file this function made
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path) // #nosec G703 -- callers build path from Skalet's own folders
}

// WriteJSON writes value as indented JSON, atomically.
func WriteJSON(path string, value any) error {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return err
	}
	return WriteAtomic(path, out.Bytes())
}
