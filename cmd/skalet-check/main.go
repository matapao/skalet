// Command skalet-check runs the repository's Go checks without a package manager.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	coverage := flag.Bool("coverage", false, "enforce the repository's 74 percent Go statement coverage floor")
	extended := flag.Bool("extended", false, "also run pinned static analyzers")
	live := flag.Bool("live", false, "also check called code against the Go vulnerability database")
	first := flag.Bool("first", false, "check the first product build")
	flag.Parse()
	if err := checks(*coverage, *extended, *live, *first); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func output(program string, args ...string) (string, error) {
	cmd := exec.CommandContext(context.Background(), program, args...) // #nosec G204 G702 -- fixed repository check tool and arguments, no shell.
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	return strings.TrimSpace(string(b)), err
}
func runGo(args ...string) error {
	const program = "go"
	fmt.Println(program, strings.Join(args, " "))
	cmd := exec.CommandContext(context.Background(), program, args...) // #nosec G204 G702 -- fixed repository check tool and arguments, no shell.
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
func boundary() error {
	return filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || p == "bin" || p == ".claude" || p == ".codex" || p == ".agents" || p == ".skalet" {
				return filepath.SkipDir
			}
			if d.Name() == "node_modules" {
				return fmt.Errorf("unexpected package manager directory: %s", p)
			}
			return nil
		}
		path := filepath.ToSlash(p)
		switch d.Name() {
		case "package.json", "pnpm-lock.yaml", "yarn.lock", "package-lock.json":
			return fmt.Errorf("unexpected Node manifest: %s", p)
		}
		switch filepath.Ext(p) {
		case ".js", ".ts", ".tsx", ".mjs", ".cjs", ".mts", ".cts", ".jsx":
			browser := strings.HasPrefix(path, "web/") || strings.HasPrefix(path, "internal/webui/dist/") || strings.HasPrefix(path, "examples/") && strings.Contains(path, "/web/") || path == "internal/front/frame-bootstrap.js" || path == "internal/launcher/view-events.js" || path == "internal/launcher/view-host.js"
			if !browser {
				return fmt.Errorf("JavaScript or TypeScript outside browser assets: %s", p)
			}
		}
		return nil
	})
}
func checks(coverage, extended, live, first bool) error {
	if err := boundary(); err != nil {
		return err
	}
	for _, c := range [][]string{{"gofmt", "-l", "."}, {"go", "mod", "tidy", "-diff"}, {"go", "list", "-m", "-f", "{{if not .Main}}{{.Path}}{{end}}", "all"}} {
		out, err := output(c[0], c[1:]...)
		if err != nil {
			return err
		}
		if out != "" {
			return fmt.Errorf("%s: %s", strings.Join(c, " "), out)
		}
	}
	tags := []string{}
	if first {
		tags = []string{"-tags", "first"}
	}
	if err := runGo("mod", "verify"); err != nil {
		return err
	}
	if err := runGo(append(append([]string{"vet"}, tags...), "./...")...); err != nil {
		return err
	}
	if extended {
		for _, tool := range [][]string{{"github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0", "run", "./..."}, {"go.uber.org/nilaway/cmd/nilaway@v0.0.0-20261123170355-271eb36a4349", "-include-pkgs=skalet.app/skalet", "./..."}} {
			if err := runGo(append([]string{"run"}, tool...)...); err != nil {
				return err
			}
		}
		out, err := output("go", "run", "golang.org/x/tools/cmd/deadcode@v0.53.0", "-test", "./...")
		if err != nil {
			return err
		}
		if out != "" {
			return errors.New(out)
		}
	}
	if live {
		if err := runGo("run", "golang.org/x/vuln/cmd/govulncheck@v1.10.0", "./..."); err != nil {
			return err
		}
	}
	args := append([]string{"test", "-race", "-shuffle=on", "-count=1"}, tags...)
	if !coverage {
		return runGo(append(args, "./...")...)
	}
	temp, err := os.MkdirTemp("", "skalet-coverage-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	profile := filepath.Join(temp, "coverage.out")
	if err := runGo(append(args, "-coverpkg=./...", "-coverprofile="+profile, "./...")...); err != nil {
		return err
	}
	summary, err := output("go", "tool", "cover", "-func="+profile)
	if err != nil {
		return err
	}
	for line := range bytes.Lines([]byte(summary)) {
		if bytes.HasPrefix(line, []byte("total:")) {
			fields := strings.Fields(string(line))
			val, err := strconv.ParseFloat(strings.TrimSuffix(fields[len(fields)-1], "%"), 64)
			if err != nil {
				return err
			}
			fmt.Println(string(line))
			if val < 74 {
				return errors.New("statement coverage below 74%")
			}
			return nil
		}
	}
	return errors.New("missing Go coverage result")
}
