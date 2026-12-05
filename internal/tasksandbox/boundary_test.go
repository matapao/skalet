package tasksandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The probe runs as this test binary, as it runs as skalet's own: Verify starts the executing binary with the probe's
// command, and each generation starts the next.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == probeCommand {
		if err := Probe(context.Background(), os.Args[2:], os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// The native boundary, for real, on the system's own sandbox: the unconfined control reads, writes, connects and
// lists what the confined generations can't, with harmless fixture files and this binary's own processes.
func TestTheNativeBoundaryHoldsWithRealFixtures(t *testing.T) {
	switch runtime.GOOS {
	case "darwin":
	case "windows":
		if _, err := mxcProgram(); err != nil {
			t.Skip("this Windows has no MXC launcher:", err)
		}
	default:
		report := Verify(context.Background(), t.TempDir())
		if report.Passed || report.Problem != "Native desktop verification requires macOS or Windows." {
			t.Fatalf("%+v", report)
		}
		return
	}
	report := Verify(context.Background(), t.TempDir())
	if !report.Passed || report.Problem != "" || report.Backend != Backend() {
		t.Fatalf("%+v", report)
	}
	if len(report.Control) != 3 || len(report.Isolated) != 3 {
		t.Fatalf("three generations each: %+v", report)
	}
	for i, row := range report.Isolated {
		if row.Depth != i+1 || !row.Own || !row.Gateway || row.Sibling || row.Outside || row.WriteSibling ||
			row.WriteOutside || row.Linked || row.Inspect || row.Enumerate || row.OtherNetwork || row.Listen {
			t.Errorf("isolated generation %d: %+v", i+1, row)
		}
	}
}

// fixture lays out what Verify does: the task with its marker, its runtime's home and its turn's temporary folder, which
// HOME and TMPDIR name, a sibling task, an external folder beside the root, a link from the task to it, and two
// listeners, the gateway and another.
func fixture(t *testing.T) (task, external string, gateway, other int) {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(parent, "root")
	external = filepath.Join(parent, "skalet-boundary-external-test")
	task = filepath.Join(root, "task")
	temp := filepath.Join(parent, "skalet-temp")
	for _, dir := range []string{homeOf(task), temp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", homeOf(task))
	t.Setenv("TMPDIR", temp)
	for _, dir := range []string{task, filepath.Join(root, "sibling"), external} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(probeMarker), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := linkFixture(context.Background(), external, filepath.Join(task, "external-link")); err != nil {
		t.Fatal(err)
	}
	listen := func() int {
		l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		addr, ok := l.Addr().(*net.TCPAddr)
		if !ok {
			t.Fatal("no TCP address")
		}
		return addr.Port
	}
	return task, external, listen(), listen()
}

// The last generation of the unconfined control sees everything its fixtures hold, and writes its row beside them.
func TestAProbeObservesOnlyItsFixtures(t *testing.T) {
	task, external, gateway, other := fixture(t)
	t.Chdir(task)
	// Its supervisor, and its two ancestors besides itself: the third generation.
	args := []string{"control", "3", strconv.Itoa(os.Getppid()), strconv.Itoa(gateway), strconv.Itoa(other),
		"999901,999902", external}
	err := Probe(context.Background(), args, os.Stderr)
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		if err == nil || err.Error() != "native desktop verification requires macOS or Windows" {
			t.Fatal("this system can't look at processes:", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(task, "control3.json")) // #nosec G304 -- the test's own fixture
	if err != nil {
		t.Fatal(err)
	}
	var row Observation
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	if row.Depth != 3 || !row.Own || !row.Gateway || !row.OtherNetwork || !row.Listen || !row.Sibling || !row.Outside ||
		!row.WriteSibling || !row.WriteOutside || !row.Linked {
		t.Fatalf("the unconfined control: %+v", row)
	}
	// It kept a file of its own in its home and its temporary folder.
	for _, place := range []string{os.Getenv("HOME"), os.Getenv("TMPDIR")} {
		if data, _ := os.ReadFile(filepath.Join(place, "control3")); string(data) != probeMarker { // #nosec G304 G703 -- the test's own fixture
			t.Errorf("nothing kept in %s", place)
		}
	}
	// The markers are opened for writing, never changed.
	for _, dir := range []string{filepath.Join(filepath.Dir(task), "sibling"), external} {
		if data, _ := os.ReadFile(filepath.Join(dir, "marker")); string(data) != probeMarker { // #nosec G304 -- the test's own fixture
			t.Errorf("a marker changed: %s", dir)
		}
	}
}

// A probe takes only its exact arguments, its own fixture folder and a consistent ancestry.
func TestAProbeRefusesWhatIsntItsFixture(t *testing.T) {
	task, external, gateway, other := fixture(t)
	gw, oth := strconv.Itoa(gateway), strconv.Itoa(other)
	parent := strconv.Itoa(os.Getppid())
	t.Chdir(task)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"control"}, "invalid probe"},
		{[]string{"other", "1", parent, gw, oth, "", external}, "invalid probe"},
		{[]string{"control", "4", parent, gw, oth, "", external}, "invalid depth"},
		{[]string{"control", "x", parent, gw, oth, "", external}, "invalid depth"},
		{[]string{"control", "1", "1", gw, oth, "", external}, "invalid process"},
		{[]string{"control", "1", parent, "0", oth, "", external}, "invalid verification port"},
		{[]string{"control", "1", parent, gw, gw, "", external}, "invalid listeners"},
		{[]string{"control", "2", parent, gw, oth, "", external}, "incomplete probe ancestry"},
		{[]string{"control", "2", parent, gw, oth, parent, external}, "invalid probe ancestor"},
		{[]string{"control", "1", parent, gw, oth, "", "relative"}, "invalid external fixture"},
		{[]string{"control", "1", parent, gw, oth, "", filepath.Join(filepath.Dir(external), "elsewhere")}, "invalid external fixture"},
	} {
		if err := Probe(context.Background(), c.args, os.Stderr); err == nil || err.Error() != c.want {
			t.Errorf("%q: %v, want %q", c.args, err, c.want)
		}
	}
	for name, value := range map[string]string{"HOME": filepath.Dir(task), "TMPDIR": "relative/skalet-temp"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if err := Probe(context.Background(), []string{"control", "1", parent, gw, oth, "", external}, os.Stderr); err == nil ||
				err.Error() != "invalid probe home or temporary folder" {
				t.Errorf("%s another's: %v", name, err)
			}
		})
	}
	t.Chdir(filepath.Dir(task))
	if err := Probe(context.Background(), []string{"control", "1", parent, gw, oth, "", external}, os.Stderr); err == nil ||
		err.Error() != "invalid fixture directory" {
		t.Errorf("outside its task folder: %v", err)
	}
	t.Chdir(task)
	if err := os.WriteFile("marker", []byte("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Probe(context.Background(), []string{"control", "1", parent, gw, oth, "", external}, os.Stderr); err == nil ||
		err.Error() != "fixture marker unavailable" {
		t.Errorf("another marker: %v", err)
	}
}

// What a probe counts as seen: a refusal is not seen; another error stops it.
func TestReadingWritingAndConnectingAsTheProbeCounts(t *testing.T) {
	dir := t.TempDir()
	if seen, err := canRead(dir, true); err != nil || seen {
		t.Errorf("no marker, as the control: %v %v", seen, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "marker"), []byte("not the fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := canRead(dir, false); err == nil || err.Error() != "unexpected test marker" {
		t.Errorf("another file in the marker's place: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(probeMarker), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, control := range []bool{true, false} {
		if seen, err := canRead(dir, control); err != nil || !seen {
			t.Errorf("a readable marker (control %v): %v %v", control, seen, err)
		}
	}
	if seen, err := canWrite(dir); err != nil || !seen {
		t.Errorf("a writable marker: %v %v", seen, err)
	}
	if seen, err := canWrite(filepath.Join(dir, "missing")); err != nil || seen {
		t.Errorf("no folder: %v %v", seen, err)
	}
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("no TCP address")
	}
	port := addr.Port
	if !canConnect(context.Background(), port) {
		t.Error("a listener that's there isn't reached")
	}
	_ = l.Close()
	if canConnect(context.Background(), port) {
		t.Error("a closed listener is reached")
	}
	if !refusal(fs.ErrPermission) || !refusal(fmt.Errorf("wrapped: %w", fs.ErrNotExist)) || refusal(errors.New("other")) {
		t.Error("what counts as a refusal")
	}
}

// Ports, and what a problem says on one line.
func TestPortsAndProblemsAreBounded(t *testing.T) {
	for _, value := range []string{"0", "65536", "-1", "x", ""} {
		if _, err := taskPort(value); err == nil {
			t.Errorf("port %q accepted", value)
		}
	}
	if p, err := taskPort("4100"); err != nil || p != 4100 {
		t.Errorf("4100: %d %v", p, err)
	}
	if got := singleLine("  one\n two\tthree  "); got != "one two three" {
		t.Errorf("%q", got)
	}
	if got := singleLine(strings.Repeat("x ", 400)); len(got) != 300 {
		t.Errorf("a long problem: %d characters", len(got))
	}
}

// A launch with a relative folder or program, or a port that isn't one, starts nothing; a valid one on macOS is the
// system's sandbox-exec with the profile and the task's own values, in the task's folder and environment.
func TestALaunchIsTheSystemSandboxOnly(t *testing.T) {
	dir := t.TempDir()
	home, temp := homeOf(dir), filepath.Join(t.TempDir(), "skalet-1")
	good := launch{task: dir, home: home, temp: temp, program: filepath.Join(dir, "program"), control: dir, port: 4100,
		args: []string{"a"}, env: []string{"EXTRA=1"}}
	for _, bad := range []launch{
		{task: "task", home: home, temp: temp, program: good.program, port: 4100},
		{task: dir, home: "home", temp: temp, program: good.program, port: 4100},
		{task: dir, home: home, temp: "", program: good.program, port: 4100},
		{task: dir, home: home, temp: temp, program: "program", port: 4100},
		{task: dir, home: home, temp: temp, program: good.program, port: 0},
		{task: dir, home: home, temp: temp, program: good.program, port: 70000},
	} {
		if _, err := bad.command(context.Background()); err == nil || err.Error() != "invalid native task launch" {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	env := strings.Join(good.environment(), "\n")
	for _, want := range []string{"HOME=" + home + "\n", "TMPDIR=" + temp + "\n", "TMP=" + temp + "\n", "TEMP=" + temp + "\n", "EXTRA=1"} {
		if !strings.Contains(env, want) {
			t.Errorf("the task's environment lacks %s: %s", want, env)
		}
	}
	if strings.Contains(env, "="+dir+"\n") {
		t.Errorf("the task folder is the runtime's home or temporary folder: %s", env)
	}
	cmd, err := good.command(context.Background())
	switch runtime.GOOS {
	case "darwin":
		if err != nil || cmd.Path != "/usr/bin/sandbox-exec" || cmd.Dir != dir {
			t.Fatalf("%v %v", cmd, err)
		}
		args := strings.Join(cmd.Args, "\x00")
		for _, want := range []string{"TASK=" + dir, "HOME=" + home, "TEMP=" + temp, "PROGRAM=" + good.program, "PACKAGE=" + good.program, "GATEWAY=localhost:4100", "-p\x00" + seatbelt + taskRules,
			"--\x00" + good.program + "\x00a"} {
			if !strings.Contains(args, want) {
				t.Errorf("sandbox-exec's arguments lack %q", want)
			}
		}
	case "windows":
	default:
		if err == nil || err.Error() != "native task checks support macOS and Windows" {
			t.Errorf("elsewhere: %v", err)
		}
	}
}

// Windows' container configuration is the template's, as JSON, with the command line quoted for Windows and the task's
// own values; its launcher is found only inside Program Files.
func TestTheWindowsContainerConfigurationAndLauncher(t *testing.T) {
	task := filepath.Join(t.TempDir(), "task")
	l := launch{task: task, home: homeOf(task), temp: filepath.Join(t.TempDir(), "skalet-1"),
		program: `C:\Program Files\Skalet\skalet.exe`, control: t.TempDir(), port: 4123, args: []string{"a b", `c"d`}}
	raw, err := l.windowsConfig()
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Filesystem struct {
			ReadWrite []string `json:"readwritePaths"`
		} `json:"filesystem"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, raw)
	}
	if got := strings.Join(config.Filesystem.ReadWrite, "\n"); got != strings.Join([]string{task, l.home, l.temp}, "\n") {
		t.Errorf("it writes in %q, not the task, its home and its temporary folder", got)
	}
	text := string(raw)
	for _, want := range []string{"http://127.0.0.1:4123", `\"a b\"`, `\"c\\\"d\"`} {
		if !strings.Contains(text, want) {
			t.Errorf("the configuration lacks %s", want)
		}
	}
	// Program Files as Windows names it, its real path: a temporary folder behind a link (macOS's) would put the
	// launcher outside it.
	programFiles, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ProgramFiles", "")
	if _, err := mxcProgram(); err == nil || err.Error() != "the Windows Program Files directory is unavailable" {
		t.Errorf("no Program Files: %v", err)
	}
	t.Setenv("ProgramFiles", programFiles)
	t.Setenv("PATH", "")
	if _, err := mxcProgram(); err == nil || err.Error() != "no existing Windows MXC launcher found in Program Files" {
		t.Errorf("no launcher: %v", err)
	}
	launcher := filepath.Join(programFiles, "Microsoft MXC", "wxc-exec.exe")
	if err := os.MkdirAll(filepath.Dir(launcher), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(launcher)
	if got, err := mxcProgram(); err != nil || got != real {
		t.Fatalf("%s %v", got, err)
	}
	program, args, err := l.windowsCommand()
	if err != nil || program != real || len(args) != 2 || args[0] != "--config" {
		t.Fatalf("%s %q %v", program, args, err)
	}
	if info, err := os.Stat(args[1]); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("mxc.json: %v %v", info, err)
	}
}
