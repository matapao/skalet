package system

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"skalet.app/skalet/schemas"
)

// healthTime is how long status waits for the service's launcher to answer: it runs on this computer's loopback.
const healthTime = 3 * time.Second

// Status is what skalet system status says: whether Skalet's service is set up, and whether it answers.
type Status struct {
	Layout    Layout
	User      bool   // Skalet's user is there
	Installed bool   // its unit, plist or task is there
	Node      Node   // the Node its definition gives it; none where it runs the one on its PATH
	Launcher  string // the launcher's address the service wrote, when it did
	Answers   bool   // the launcher answered at that address
	Problem   string // why the address couldn't be read, when it couldn't
}

// ReadStatus reads the status: from s, the launcher's file (read) and an answer at its address (health).
func ReadStatus(l Layout, s State, read func(string) ([]byte, error), health func(string) bool) Status {
	st := Status{Layout: l, User: s.UserExists, Installed: s.Installed}
	if definition, err := read(l.Service); err == nil {
		st.Node = NodeOf(definition)
	}
	data, err := read(l.Launcher)
	if err != nil {
		st.Problem = "no launcher's address at " + l.Launcher
		return st
	}
	value, err := schemas.Parse("start", data)
	record, ok := value.(map[string]any)
	if err != nil || !ok || record["existing"] != true {
		st.Problem = l.Launcher + " is not a launcher's address as Skalet writes it"
		return st
	}
	st.Launcher, _ = record["launcher"].(string)
	st.Answers = health(st.Launcher)
	return st
}

// Health is whether a launcher on loopback answers its health check in time.
func Health(launcher string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), healthTime)
	defer cancel()
	// launcher came from Skalet's own file and its schema, which takes only http://127.0.0.1:<port>.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, launcher+"/api/health", nil) // #nosec G704 -- loopback only
	if err != nil {
		return false
	}
	response, err := http.DefaultClient.Do(request) // #nosec G704 -- loopback only
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// Print writes the status for the person.
func (st Status) Print(out io.Writer) {
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	_, _ = fmt.Fprintf(out, "Skalet's own user (%s): %s\n", st.Layout.User, yes(st.User))
	_, _ = fmt.Fprintf(out, "Its service (%s): %s\n", st.Layout.Service, yes(st.Installed))
	switch {
	case !st.Installed:
	case st.Node.Program == "":
		_, _ = fmt.Fprintln(out, "Its Node: none given, so the node on its PATH")
	case st.Node.Electron:
		_, _ = fmt.Fprintf(out, "Its Node: %s (Electron, run as Node)\n", st.Node.Program)
	default:
		_, _ = fmt.Fprintf(out, "Its Node: %s\n", st.Node.Program)
	}
	if st.Problem != "" {
		_, _ = fmt.Fprintf(out, "Its launcher: %s\n", st.Problem)
		return
	}
	_, _ = fmt.Fprintf(out, "Its launcher: %s, answering: %s\n", st.Launcher, yes(st.Answers))
}
