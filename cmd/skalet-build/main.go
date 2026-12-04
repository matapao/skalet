// Command skalet-build builds the embedded browser assets and release binaries from the repository root.
package main

import (
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"skalet.app/skalet/internal/device"
)

func run(env []string, program string, args ...string) error {
	cmd := exec.CommandContext(context.Background(), program, args...) // #nosec G204 G702 -- developer-selected native build or browser test tool, invoked without a shell.
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), env...)
	return cmd.Run()
}

func main() {
	if err := build(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func build(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: skalet-build web|browser-tests|binaries|installer [flags]")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	variant := f.String("variant", "", "full or first")
	var check, release, manual bool
	if args[0] == "browser-tests" {
		f.BoolVar(&manual, "manual", false, "print the test page and wait for a browser")
	}
	if args[0] == "web" {
		f.BoolVar(&check, "check", false, "compare the embedded browser assets")
	}
	if args[0] == "installer" {
		f.BoolVar(&release, "release", false, "sign and notarize on macOS")
	}
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if *variant != "" && *variant != "full" && *variant != "first" {
		return errors.New("unknown variant")
	}
	if args[0] == "browser-tests" && f.NArg() == 0 {
		return browserTests(manual)
	}
	if args[0] == "web" && f.NArg() == 0 {
		return buildWeb(*variant, check)
	}
	if *variant == "" {
		*variant = "full"
	}
	if args[0] == "installer" && f.NArg() == 0 {
		return installer(*variant, release)
	}
	if args[0] != "binaries" {
		return errors.New("invalid build arguments")
	}
	specs := f.Args()
	if len(specs) == 0 {
		specs = []string{""}
	}
	for _, spec := range specs {
		if _, err := binary(*variant, spec); err != nil {
			return err
		}
	}
	return nil
}

var targetRE = regexp.MustCompile(`^(linux|darwin|windows)/(amd64|arm64)$|^linux/arm/(6|7)$`)
var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?$`)

func binary(variant, spec string) (string, error) {
	env := []string{"CGO_ENABLED=0"}
	name := "skalet"
	osName := runtime.GOOS
	if spec != "" {
		if !targetRE.MatchString(spec) {
			return "", errors.New("invalid build target: " + spec)
		}
		p := strings.Split(spec, "/")
		osName = p[0]
		name += "-" + p[0] + "-" + p[1]
		env = append(env, "GOOS="+p[0], "GOARCH="+p[1])
		if len(p) == 3 {
			name += "v" + p[2]
			env = append(env, "GOARM="+p[2])
		}
	}
	flags := []string{"build", "-trimpath"}
	if variant == "first" {
		name += "-first"
		flags = append(flags, "-tags", "first")
	}
	if osName == "windows" {
		name += ".exe"
	}
	ldflags := "-s -w"
	if version, ok := os.LookupEnv("SKALET_VERSION"); ok {
		if !versionRE.MatchString(version) {
			return "", errors.New("invalid SKALET_VERSION")
		}
		ldflags += " -X skalet.app/skalet/internal/version.Version=" + version
	}
	out := filepath.Join("bin", name)
	return out, run(env, "go", append(flags, "-ldflags="+ldflags, "-o", out, "./cmd/skalet")...)
}

const esbuildVersion = "0.28.2"

func browserCompiler() (string, error) {
	program := os.Getenv("ESBUILD")
	if program == "" {
		program = "esbuild"
	}
	at, err := exec.LookPath(program)
	if err != nil {
		return "", fmt.Errorf("install the native bundler with go install github.com/evanw/esbuild/cmd/esbuild@v%s", esbuildVersion)
	}
	at, err = filepath.Abs(at)
	if err != nil {
		return "", err
	}
	native, err := device.VendorProgram(at)
	if err != nil {
		return "", errors.New("ESBUILD must select the standalone native esbuild executable")
	}
	// Build assets only with the standalone compiler. No interpreter is needed on a builder.
	file, err := os.Open(native) // #nosec G304 G703 -- developer-selected browser compiler, inspected before use.
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	switch runtime.GOOS {
	case "darwin":
		_, err = macho.NewFile(file)
		if err != nil {
			_, err = macho.NewFatFile(file)
		}
	case "linux":
		_, err = elf.NewFile(file)
	case "windows":
		_, err = pe.NewFile(file)
	default:
		err = errors.New("unsupported build host")
	}
	if err != nil {
		return "", errors.New("ESBUILD must select the standalone native compiler")
	}
	got, err := exec.CommandContext(context.Background(), native, "--version").Output() // #nosec G204 G702 -- developer-selected native build or browser test tool, invoked without a shell.
	if err != nil || strings.TrimSpace(string(got)) != esbuildVersion {
		return "", fmt.Errorf("esbuild %s is required", esbuildVersion)
	}
	return native, nil
}
func copyFile(from, to string, mode fs.FileMode) error {
	data, err := os.ReadFile(from) // #nosec G304 G703 -- repository build input or privately staged output.
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil { // #nosec G301 G703 -- staged public assets must be readable by the installed service.
		return err
	}
	return os.WriteFile(to, data, mode) // #nosec G703 -- fixed build members inside the private staging or validated release output directory.
}
