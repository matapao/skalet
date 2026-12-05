package tasksandbox

// A turn works in a folder, and its runtime keeps what is its own beside it: the runtime's home (homeOf), its HOME,
// where it and its tools keep their caches and settings and, on an endpoint's model, its sessions (.config). The home
// lasts as long as the folder, and what reaches the folder's files (OpenFolder) doesn't reach it. Each turn also has a
// temporary folder of its own (turnTemp), made before it and removed after, which no other turn reaches.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
)

// homeOf is the runtime's home for folder: beside it, by the folder's name and ".home", which no folder's name ends in.
func homeOf(folder string) string { return folder + ".home" }

// runtimeHome makes folder's home, private to the service, when a turn first works there, and answers it. An earlier
// Skalet kept the runtimes' state in the folder itself, in .config: that folder, and nothing else of the folder, moves
// into the new home, so the folder's sessions on an endpoint's model resume. A .config that is a link or a file is the
// folder's own, and stays. Run calls it holding the folder's launch lock, so no runtime works there meanwhile.
func runtimeHome(ctx context.Context, folder string) (string, error) {
	home := homeOf(folder)
	err := os.Mkdir(home, 0o700)
	if errors.Is(err, fs.ErrExist) {
		return home, checkWorkspaceDir(ctx, home, "resume")
	}
	if err != nil {
		return "", err
	}
	if err := checkWorkspaceDir(ctx, home, "resume"); err != nil {
		return "", err
	}
	state := filepath.Join(folder, ".config")
	info, err := os.Lstat(state)
	switch {
	case err == nil && info.IsDir():
		err = os.Rename(state, filepath.Join(home, ".config"))
	case errors.Is(err, fs.ErrNotExist), err == nil:
		err = nil
	}
	if err != nil {
		_ = os.Remove(home) // made anew, and the state moved, at the next turn
		return "", err
	}
	return home, nil
}

// tempPathMax bounds the path of Claude Code's own folder in a turn's temporary folder, <temp>/claude-<uid>: Claude
// Code (2.1.337) gives a command in its sandbox that folder as its TMPDIR only while the path is at most 44 bytes, so
// that the Unix sockets tools make there stay within macOS's 104 bytes for a socket's path. Past it, the command gets
// /tmp/claude-<uid>, which every turn of Skalet's user would share, and its sandbox doesn't let it write there.
const tempPathMax = 44

// tempRoot is where turns' temporary folders are made: /tmp, short enough for tempPathMax, by the real name Seatbelt
// matches on macOS; on Windows, the system's.
func tempRoot() string {
	switch runtime.GOOS {
	case "darwin":
		return "/private/tmp"
	case "windows":
		return os.TempDir()
	}
	return "/tmp"
}

// turnTemp is a new temporary folder for one turn, private to the service: the runtime's TMPDIR and Claude Code's
// own (CLAUDE_CODE_TMPDIR). The func it returns removes it, once the turn has ended.
func turnTemp() (string, func(), error) {
	dir, err := os.MkdirTemp(tempRoot(), "skalet-")
	if err != nil {
		return "", nil, err
	}
	remove := func() { _ = os.RemoveAll(dir) }
	// Claude Code names its folder by the user's id on macOS and Linux, and has no such limit on Windows.
	if runtime.GOOS != "windows" && len(filepath.Join(dir, "claude-"+strconv.Itoa(os.Geteuid()))) > tempPathMax {
		remove()
		return "", nil, errors.New("a turn's temporary folder would be too long for its runtime")
	}
	return dir, remove, nil
}
