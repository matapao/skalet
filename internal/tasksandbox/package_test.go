package tasksandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// writeFixture writes a harmless fixture program, its folders made.
func writeFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil { // #nosec G306 -- a fixture program, which runs
		t.Fatal(err)
	}
}

// Codex's installer keeps its program in a release of its package and links it from .local/bin: the program is taken
// there, its sandbox reads and runs that release, and anything else under the installer's folder is refused.
func TestCodexsPackageIsAProgramsPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Codex's Windows installer puts its program under Programs, a place of its own")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	release := filepath.Join(home, codexReleases, "1.2.0")
	program := filepath.Join(release, "bin", "codex")
	writeFixture(t, program, "#!/bin/sh\n")
	link := filepath.Join(home, ".local", "bin", "codex")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(program, link); err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	if got, err := r.Program(link); err != nil || got != program {
		t.Fatal("Codex's package wasn't taken", got, err)
	}
	stray := filepath.Join(home, ".codex", "bin", "codex")
	writeFixture(t, stray, "#!/bin/sh\n")
	if _, err := r.Program(stray); err == nil {
		t.Fatal("a program elsewhere in Codex's folder was taken")
	}
	if packageOf(program) != release || packageOf("/usr/local/bin/claude") != "/usr/local/bin/claude" || packageOf(stray) != stray {
		t.Fatal("a program's package", packageOf(program))
	}
}

// For real, on the system's own sandbox, with harmless files: a program in its package runs the tools the package
// brings, and reads no other release beside it.
func TestAPackagedProgramRunsItsOwnToolsWithRealFixtures(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the errands' profile is macOS Seatbelt's")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	release, other := filepath.Join(home, codexReleases, "1.2.0"), filepath.Join(home, codexReleases, "1.1.0", "bin", "codex")
	program := filepath.Join(release, "bin", "codex")
	writeFixture(t, program, "#!/bin/bash\n\"${0%/*}/../codex-path/rg\" && echo ran-own-tool\ncat \"$OTHER\" && echo read-other-release; true\n")
	writeFixture(t, filepath.Join(release, "codex-path", "rg"), "#!/bin/bash\ntrue\n")
	writeFixture(t, other, probeMarker)
	own := filepath.Join(home, "runtime")
	if err := os.Mkdir(own, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd, err := errand(t.Context(), "CODEX_HOME", program, own, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(cmd.Env, "OTHER="+other)
	if out, err := cmd.Output(); err != nil || string(out) != "ran-own-tool\n" {
		t.Errorf("a packaged program in its sandbox: %q %v", out, err)
	}
}
