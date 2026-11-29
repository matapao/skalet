package apps

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Node is how Skalet runs Node apps: the system's node, or the desktop shell's own Electron run as Node.
type Node struct {
	Program  string
	Electron bool   // runs with ELECTRON_RUN_AS_NODE=1
	Version  string // as process.versions.node says it
}

// FindNode looks for Node: SKALET_NODE (with SKALET_NODE_ELECTRON=1 for Electron), else node on PATH.
func FindNode(ctx context.Context) (Node, bool) {
	node := Node{Program: os.Getenv("SKALET_NODE"), Electron: os.Getenv("SKALET_NODE_ELECTRON") == "1"}
	if node.Program == "" {
		found, err := exec.LookPath("node")
		if err != nil {
			return Node{}, false
		}
		node.Program = found
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// #nosec G204 -- the Node the owner's system or shell names
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- the Node the owner's system or shell names, asked its version
	cmd := exec.CommandContext(ctx, node.Program, "-p", "process.versions.node")
	cmd.Env = append(os.Environ(), node.Env()...)
	out, err := cmd.Output()
	version := strings.TrimSpace(string(out))
	if err != nil || version == "" || strings.ContainsAny(version, " \n") {
		return Node{}, false
	}
	node.Version = version
	return node, true
}

// Env is what running this Node needs in a process's environment.
func (n Node) Env() []string {
	if n.Electron {
		return []string{"ELECTRON_RUN_AS_NODE=1"}
	}
	return nil
}
