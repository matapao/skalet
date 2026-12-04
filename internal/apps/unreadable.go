package apps

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/schemas"
)

// Unreadable names each app installed in data that this Skalet can't read, with why, as Open would list it: what an
// administrator's install says before it puts this Skalet in place of the one that installed them, as each then stops.
// It reads as the administrator what Skalet's own user keeps, so within data alone: a link out of it is refused.
func Unreadable(data paths.Data) ([]string, error) {
	root, err := os.OpenRoot(string(data))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(filepath.Join("state", "apps.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records appsFile
	if _, err := schemas.Parse("state-apps", raw); err != nil {
		return nil, fmt.Errorf("the record of the installed apps is damaged: %w", err)
	}
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	var names []string
	for _, id := range slices.Sorted(maps.Keys(records.Apps)) {
		if id == EngineID {
			continue // Skalet's own, which it installs again from its binary
		}
		version := records.Apps[id].Version
		if err := readableIn(root, id, version); err != nil {
			names = append(names, id+" "+version+" ("+err.Error()+")")
		}
	}
	return names, nil
}

// readableIn is why the app Skalet's record names can't be read from its folder under root, or nil.
func readableIn(root *os.Root, id, version string) error {
	folder, err := root.OpenRoot(filepath.Join("apps", id, version))
	if err != nil {
		return errors.New("its folder is missing, or a link out of Skalet's data folder")
	}
	defer func() { _ = folder.Close() }()
	_, err = recorded(folder.FS(), id, version)
	return err
}
