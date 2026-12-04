package tasksandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func linkFixture(ctx context.Context, target, link string) error {
	if err := os.Symlink(target, link); err == nil {
		return nil
	}
	// Directory junctions work for standard Windows accounts without symlink privilege.
	// MKLINK is a cmd builtin. Refuse shell expansion characters even in parent paths.
	if strings.ContainsAny(target+link, "\r\n\"&|<>^%!") {
		return errors.New("cannot safely name the junction fixture")
	}
	system := os.Getenv("SystemRoot")
	if !filepath.IsAbs(system) {
		return errors.New("the Windows system directory is unavailable")
	}
	cmd := exec.CommandContext(ctx, filepath.Join(system, "System32", "cmd.exe"), "/d", "/v:off", "/c", "mklink", "/J", link, target) // #nosec G204 G702 -- fixed builtin on synthetic absolute paths, shell metacharacters rejected.
	return cmd.Run()
}
