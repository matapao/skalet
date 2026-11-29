package apps

import (
	"context"
	"io"
	"os/exec"
	"time"
)

// process is one run of an app's service: started in a process group of its own, so stopping it stops what it
// started too, with stdin a pipe that closes when Skalet goes (SKALET_EXIT_WITH_STDIN).
type process struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{}
	err   error // why it ended, once done is closed
}

func spawn(ctx context.Context, program string, args []string, dir string, env []string, log io.Writer) (*process, error) {
	// The program is the app's own, as its manifest names it; installing an app is installing software. Stop ends
	// it, never the context: a run outlives the request that started it.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- the installed app's own program: installing an app is installing software
	cmd := exec.CommandContext(context.WithoutCancel(ctx), program, args...) // #nosec G204 G702 -- the installed app's program
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = log
	cmd.Stderr = log
	groupOf(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, stdin: stdin, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// stop asks the process to end (its stdin closes, then SIGTERM to its group) and ends it after grace if it lingers.
func (p *process) stop(grace time.Duration) {
	_ = p.stdin.Close()
	terminate(p.cmd)
	select {
	case <-p.done:
	case <-time.After(grace):
		kill(p.cmd)
		<-p.done
	}
}

func (p *process) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}
