//go:build !windows

package tasksandbox

import (
	"context"
	"os"
)

func linkFixture(_ context.Context, target, link string) error { return os.Symlink(target, link) }
