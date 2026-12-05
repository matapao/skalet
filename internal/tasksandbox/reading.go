package tasksandbox

// A turn may answer another turn's question by reading the asker's task folder: that folder is its working folder,
// read-only, and the asker's runtime home beside it, with its runtimes' state, out of its reach. Its own home and
// temporary folder are a scratch folder's, removed after. A turn that keeps nothing (an inference turn) runs in a
// scratch folder alone.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

// readingRules let a reading turn read the asker's folder, and nothing beside it: nothing here lets it write.
const readingRules = `
(allow file-read* (subpath (param "READ")))
`

// NewSession is a new session id for a turn that starts one.
func NewSession() string { return uuid() }

// Scratch is a new, empty task folder, private to the service account, for a turn that keeps nothing: the func it
// returns removes it, with the runtime's home its turn made beside it, once the turn has ended.
func (r *Runner) Scratch(ctx context.Context) (string, func(), error) {
	if r == nil {
		return "", nil, errors.New("no task runner")
	}
	root := filepath.Join(r.home, "tasks")
	if err := checkWorkspaceDir(ctx, root, "create"); err != nil {
		return "", nil, err
	}
	id := uuid()
	folder := filepath.Join(root, id)
	if err := checkWorkspaceDir(ctx, folder, "create"); err != nil {
		return "", nil, err
	}
	return id, func() { _ = os.RemoveAll(folder); _ = os.RemoveAll(homeOf(folder)) }, nil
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
	return seatbelt + taskRules + readingRules, []string{"-D", "READ=" + l.reads}, nil
}

// readingClaude sets Claude Code's settings and tools for a session that reads folder: its own sandbox (on its own
// sign-in) lets its shell read the folder but not write there, its working folder, which it would otherwise write, and
// it has no tool that writes files. The runtimes' state is beside the folder, in the asker's home, which neither its
// sandbox nor its tools reach.
func readingClaude(settings map[string]any, folder string, args []string) ([]string, error) {
	sandbox, _ := settings["sandbox"].(map[string]any)
	if files, _ := sandbox["filesystem"].(map[string]any); files != nil {
		readable, _ := files["allowRead"].([]any)
		kept, _ := files["denyWrite"].([]any)
		files["allowRead"], files["denyWrite"] = append(readable, folder), append(kept, folder)
	}
	args = slices.Clone(args)
	at := slices.Index(args, "--tools")
	if at < 0 || at+1 >= len(args) {
		return nil, errors.New("the arguments for Claude Code name no tools")
	}
	args[at+1] = "Read,Glob,Grep,Bash"
	return args, nil
}
