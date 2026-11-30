package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os/signal"
	"syscall"

	"skalet.app/skalet/internal/admin"
	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
)

// mcpCommand is Skalet's own MCP server, over stdin and stdout (internal/admin): for an agent, or another Skalet, that
// manages the Skalet on this data folder. It listens on no port: an agent runs it, here or over SSH, and it reaches the
// running Skalet's launcher on loopback, as the other commands do.
func mcpCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data", "", "the data folder (default SKALET_DATA or ~/.skalet)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unknown argument %q; see skalet help", flags.Arg(0))
	}
	dir, err := paths.DataDir(*data)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	server := &admin.Server{
		Find:     func(ctx context.Context) (string, bool) { return running(ctx, paths.Data(dir)) },
		Platform: device.Platform(),
		Owner:    owner.NewClient(ownerToken()),
	}
	return server.Serve(ctx, stdin, stdout)
}
