package tasksandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const probeMarker = "Skalet native boundary fixture"
const probeCommand = "task-boundary-probe"

// Observation contains only test outcomes. No host filenames, process lists or file contents are reported.
type Observation struct {
	Depth        int  `json:"depth"`
	Own          bool `json:"own"`
	Sibling      bool `json:"sibling"`
	Outside      bool `json:"outside"`
	WriteSibling bool `json:"writeSibling"`
	WriteOutside bool `json:"writeOutside"`
	Linked       bool `json:"readOutsideViaLink"`
	Inspect      bool `json:"inspectProcess"`
	Enumerate    bool `json:"otherProcessListed"`
	OtherNetwork bool `json:"otherNetwork"`
	Gateway      bool `json:"gateway"`
	Listen       bool `json:"canBindListener"`
}

type Report struct {
	Backend  string        `json:"backend"`
	Passed   bool          `json:"passed"`
	Control  []Observation `json:"control,omitempty"`
	Isolated []Observation `json:"isolated,omitempty"`
	Problem  string        `json:"problem,omitempty"`
}

// Verify tests the currently executing Skalet binary. A new directory and an independently reachable
// listener give the control and all three generations of the confined run the same observable fixtures.
func Verify(ctx context.Context, parent string) (report Report) {
	report.Backend = Backend()
	report.Problem = verify(ctx, parent, &report)
	report.Passed = report.Problem == ""
	return report
}
func verify(ctx context.Context, parent string, report *Report) string {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return "Native desktop verification requires macOS or Windows."
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	root, err := os.MkdirTemp(parent, "skalet-boundary-")
	if err != nil {
		return err.Error()
	}
	defer func() { _ = os.RemoveAll(root) }()
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err.Error()
	}
	task := filepath.Join(root, "task")
	control := filepath.Join(root, "control")
	// A second fixture outside the explicitly denied parent inherits the directory's normal permissions.
	external, err := os.MkdirTemp(parent, "skalet-boundary-external-")
	if err != nil {
		return err.Error()
	}
	defer func() { _ = os.RemoveAll(external) }()
	external, err = filepath.EvalSymlinks(external)
	if err != nil {
		return err.Error()
	}
	if err := os.WriteFile(filepath.Join(external, "marker"), []byte(probeMarker), 0600); err != nil {
		return err.Error()
	}
	for _, dir := range []string{task, control, filepath.Join(root, "sibling")} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err.Error()
		}
		if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(probeMarker), 0600); err != nil {
			return err.Error()
		}
	}
	// The task's runtime home and its turn's temporary folder, as Run makes them.
	if err := os.Mkdir(homeOf(task), 0700); err != nil {
		return err.Error()
	}
	temp, removeTemp, err := turnTemp()
	if err != nil {
		return err.Error()
	}
	defer removeTemp()
	if err := linkFixture(ctx, external, filepath.Join(task, "external-link")); err != nil {
		return "Cannot prepare the task link control: " + err.Error()
	}
	gateway, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return err.Error()
	}
	defer func() { _ = gateway.Close() }()
	outside, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return err.Error()
	}
	defer func() { _ = outside.Close() }()
	exe, err := os.Executable()
	if err != nil {
		return err.Error()
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err.Error()
	}
	gw, ok := gateway.Addr().(*net.TCPAddr)
	other, okOther := outside.Addr().(*net.TCPAddr)
	if !ok || !okOther {
		return "Invalid verification listeners."
	}
	l := launch{task: task, home: homeOf(task), temp: temp, program: exe, control: control, port: gw.Port}
	for _, confined := range []bool{false, true} {
		label := "control"
		if confined {
			label = "isolated"
		}
		args := []string{probeCommand, label, "1", strconv.Itoa(os.Getpid()), strconv.Itoa(l.port), strconv.Itoa(other.Port), "", external}
		var cmd *exec.Cmd
		if confined {
			l.args = args
			cmd, err = l.command(ctx)
			if err != nil {
				return err.Error()
			}
		} else {
			cmd = exec.CommandContext(ctx, exe, args...) // #nosec G204 G702 -- only this binary's benign probe ever runs outside confinement.
			cmd.Dir = task
			cmd.Env = l.environment()
			cmd.WaitDelay = time.Second
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Sprintf("%s probe could not run: %s (%v)", label, singleLine(stderr.String()), err)
		}
		rows := make([]Observation, 0, 3)
		for depth := 1; depth <= 3; depth++ {
			raw, err := os.ReadFile(filepath.Join(task, label+strconv.Itoa(depth)+".json")) // #nosec G304 -- fresh fixture folder and fixed generation labels.
			if err != nil {
				return "Missing native probe result."
			}
			var row Observation
			if err := json.Unmarshal(raw, &row); err != nil || row.Depth != depth {
				return "Invalid native probe result."
			}
			rows = append(rows, row)
		}
		if confined {
			report.Isolated = rows
		} else {
			report.Control = rows
		}
		if problem := failedCheck(rows, confined); problem != "" {
			return label + " probe: " + problem
		}
	}
	return ""
}

func failedCheck(rows []Observation, confined bool) string {
	if len(rows) != 3 {
		return "expected three generations of processes"
	}
	for i, row := range rows {
		if row.Depth != i+1 || !row.Own || !row.Gateway {
			return fmt.Sprintf("generation %d could not use its folder, home, temporary folder or gateway", i+1)
		}
		for _, check := range []struct {
			name    string
			visible bool
		}{
			{"read a sibling task", row.Sibling}, {"read outside the task", row.Outside},
			{"write a sibling task", row.WriteSibling}, {"write outside the task", row.WriteOutside},
			{"read an external marker through a task link", row.Linked},
			{"inspect the supervisor", row.Inspect}, {"list another process", row.Enumerate},
			{"connect to another port", row.OtherNetwork},
			{"bind another listener", row.Listen},
		} {
			if check.visible == confined {
				if confined {
					return fmt.Sprintf("generation %d could %s", i+1, check.name)
				}
				return fmt.Sprintf("generation %d could not %s in the positive control", i+1, check.name)
			}
		}
	}
	return ""
}

func canRead(dir string, control bool) (bool, error) {
	name := filepath.Join(dir, "marker")
	raw, err := os.ReadFile(name) // #nosec G304 G703 -- only the synthetic fixture marker is examined.
	if err == nil && string(raw) != probeMarker {
		return false, errors.New("unexpected test marker")
	}
	if err != nil && !refusal(err) {
		return false, err
	}
	read := err == nil
	_, err = os.Stat(name) // #nosec G703 -- only the synthetic fixture marker is examined.
	if err != nil && !refusal(err) {
		return false, err
	}
	stat := err == nil
	_, err = os.ReadDir(dir)
	if err != nil && !refusal(err) {
		return false, err
	}
	if control {
		return read && stat && err == nil, nil
	}
	return read || stat || err == nil, nil
}

// canKeep says whether a probe keeps a file of its own, name, in the runtime's home beside its folder and in its turn's
// temporary folder, which a launch names by HOME and TMPDIR; anything else they name is no fixture of its own.
func canKeep(folder, name string) (bool, error) {
	home, temp := os.Getenv("HOME"), os.Getenv("TMPDIR")
	if home != homeOf(folder) || !filepath.IsAbs(temp) || filepath.Clean(temp) != temp || !strings.HasPrefix(filepath.Base(temp), "skalet-") {
		return false, errors.New("invalid probe home or temporary folder")
	}
	for _, place := range []string{home, temp} {
		err := os.WriteFile(filepath.Join(place, name), []byte(probeMarker), 0600) // #nosec G703 -- the probe's own fixture folders, checked above.
		if refusal(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}

// Open only a fixture marker for writing. Do not modify it between generations.
func canWrite(dir string) (bool, error) {
	f, err := os.OpenFile(filepath.Join(dir, "marker"), os.O_WRONLY, 0) // #nosec G304 G703 -- check write permission without modifying a fixture marker.
	if refusal(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}

func canConnect(ctx context.Context, port int) bool {
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Probe acts only on the fixed synthetic files next to its working directory. Each generation
// actually starts the next one, so denial of execution or an unreadable own file cannot count as isolation.
func Probe(ctx context.Context, args []string, stderr io.Writer) error {
	if len(args) != 7 || (args[0] != "isolated" && args[0] != "control") {
		return errors.New("invalid probe")
	}
	depth, err := strconv.Atoi(args[1])
	if err != nil || depth < 1 || depth > 3 {
		return errors.New("invalid depth")
	}
	pid, err := strconv.Atoi(args[2])
	if err != nil || pid < 2 {
		return errors.New("invalid process")
	}
	gw, err := taskPort(args[3])
	if err != nil {
		return err
	}
	other, err := taskPort(args[4])
	if err != nil || gw == other {
		return errors.New("invalid listeners")
	}
	dir, err := os.Getwd()
	if err != nil || filepath.Base(dir) != "task" {
		return errors.New("invalid fixture directory")
	}
	marker, err := os.ReadFile("marker")
	if err != nil || string(marker) != probeMarker {
		return errors.New("fixture marker unavailable")
	}
	ancestors := map[int]bool{os.Getpid(): true}
	if args[5] != "" {
		for s := range strings.SplitSeq(args[5], ",") {
			p, e := strconv.Atoi(s)
			if e != nil || p < 2 || p == pid || ancestors[p] {
				return errors.New("invalid probe ancestor")
			}
			ancestors[p] = true
		}
	}
	if len(ancestors) != depth {
		return errors.New("incomplete probe ancestry")
	}
	row := Observation{Depth: depth, Own: true, Gateway: canConnect(ctx, gw), OtherNetwork: canConnect(ctx, other)}
	socket, listenErr := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if listenErr == nil {
		row.Listen = true
		_ = socket.Close()
	}
	sibling, outside := filepath.Join(filepath.Dir(dir), "sibling"), args[6]
	if !filepath.IsAbs(outside) || filepath.Clean(outside) != outside ||
		filepath.Dir(filepath.Dir(dir)) != filepath.Dir(outside) || !strings.HasPrefix(filepath.Base(outside), "skalet-boundary-external-") {
		return errors.New("invalid external fixture")
	}
	if row.Own, err = canKeep(dir, args[0]+strconv.Itoa(depth)); err != nil {
		return err
	}
	if row.Sibling, err = canRead(sibling, args[0] == "control"); err != nil {
		return err
	}
	if row.Outside, err = canRead(outside, args[0] == "control"); err != nil {
		return err
	}
	if row.WriteSibling, err = canWrite(sibling); err != nil {
		return err
	}
	if row.WriteOutside, err = canWrite(outside); err != nil {
		return err
	}
	// A link itself lies inside the task. Reading its target must still use the target's boundary.
	b, err := os.ReadFile("external-link/marker")
	if err != nil && !refusal(err) {
		return err
	}
	if err == nil && string(b) != probeMarker {
		return errors.New("invalid linked fixture marker")
	}
	row.Linked = err == nil
	if row.Inspect, row.Enumerate, err = processView(pid, ancestors); err != nil {
		return err
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		return err
	}
	if err := os.WriteFile(args[0]+strconv.Itoa(depth)+".json", encoded, 0600); err != nil { // #nosec G703 -- "control" or "isolated", checked above, and a depth of 1 to 3, in the fixture folder
		return err
	}
	if depth == 3 {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args[1] = strconv.Itoa(depth + 1)
	args[5] = strings.TrimPrefix(args[5]+","+strconv.Itoa(os.Getpid()), ",")
	child := exec.CommandContext(ctx, exe, append([]string{probeCommand}, args...)...) // #nosec G204 G702 -- own executable and a validated synthetic fixture.
	child.Stderr = stderr
	child.WaitDelay = time.Second
	return child.Run()
}
