package tasksandbox

import (
	"context"
	"errors"
)

// Open refuses real Windows tasks until ProcessContainer can enforce workspace isolation.
// Refuse workspace access here as well if a caller reaches this code independently.
func checkWorkspaceDir(context.Context, string, string) error {
	return errors.New("task workspaces require verified Windows filesystem isolation")
}
