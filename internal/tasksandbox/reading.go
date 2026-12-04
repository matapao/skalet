package tasksandbox

// A turn may answer another turn's question by reading the asker's task folder: that folder is its working folder,
// read-only, the asker's runtime state there (.config) hidden, and its own home (its runtime's state, its temporary
// files) a scratch folder of its own, removed after. A turn that keeps nothing (an inference turn) runs in a scratch
// folder alone.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

// readingRules let a reading turn read the asker's folder, all but its runtimes' state. Seatbelt takes the last rule
// that matches, so the deny holds inside the allow, and nothing here lets it write.
const readingRules = `
(allow file-read* (subpath (param "READ")))
(deny file-read* file-write* (subpath (param "HIDE")))
`

// NewSession is a new session id for a turn that starts one.
func NewSession() string { return uuid() }

// Scratch is a new, empty task folder, private to the service account, for a turn that keeps nothing: the func it
// returns removes it, once the turn has ended.
func (r *Runner) Scratch(ctx context.Context) (string, func(), error) {
	if r == nil {
		return "", nil, errors.New("no task runner")
	}
	root := filepath.Join(r.home, "tasks")
	if err := checkWorkspaceDir(ctx, root, "create"); err != nil {
		return "", nil, err
	}
	id := uuid()
	if err := checkWorkspaceDir(ctx, filepath.Join(root, id), "create"); err != nil {
		return "", nil, err
	}
	return id, func() { _ = os.RemoveAll(filepath.Join(root, id)) }, nil
}

// reading is a turn's profile, with what a launch adds to read folder: the rules and their values. Only macOS has them
// yet.
func (l launch) reading() (profile string, args []string, err error) {
	if l.reads == "" {
		return seatbelt + taskRules, nil, nil
	}
	if runtime.GOOS == "windows" {
		return "", nil, errors.New("a turn that reads another's folder runs on macOS only")
	}
	return seatbelt + taskRules + readingRules, []string{"-D", "READ=" + l.reads, "-D", "HIDE=" + filepath.Join(l.reads, ".config")}, nil
}

// readingClaude sets Claude Code's settings and tools for a session that reads folder: its tools don't see the
// runtimes' state there, its own sandbox (on its own sign-in) lets its shell read the folder but not write there, its
// working folder, which it would otherwise write, and it has no tool that writes files.
func readingClaude(settings map[string]any, folder string, args []string) ([]string, error) {
	state := filepath.Join(folder, ".config")
	permissions, _ := settings["permissions"].(map[string]any)
	denied, _ := permissions["deny"].([]any)
	if permissions == nil {
		return nil, errors.New("the settings for Claude Code have no permissions")
	}
	// An absolute path in a permission rule starts with //.
	permissions["deny"] = append(denied, "Read(/"+state+"/**)")
	sandbox, _ := settings["sandbox"].(map[string]any)
	if files, _ := sandbox["filesystem"].(map[string]any); files != nil {
		readable, _ := files["allowRead"].([]any)
		hidden, _ := files["denyRead"].([]any)
		kept, _ := files["denyWrite"].([]any)
		files["allowRead"], files["denyRead"], files["denyWrite"] = append(readable, folder), append(hidden, state), append(kept, folder)
	}
	args = slices.Clone(args)
	at := slices.Index(args, "--tools")
	if at < 0 || at+1 >= len(args) {
		return nil, errors.New("the arguments for Claude Code name no tools")
	}
	args[at+1] = "Read,Glob,Grep,Bash"
	return args, nil
}
