package tasksandbox

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
)

//go:embed profiles/processcontainer.json.tmpl
var mxcSource string

// The template contains the complete access policy. The launcher binds only concrete values.
var mxcProfile = template.Must(template.New("processcontainer").Funcs(template.FuncMap{
	"json": func(value any) (string, error) { raw, err := json.Marshal(value); return string(raw), err },
}).Parse(mxcSource))

func (l launch) windowsConfig() ([]byte, error) {
	argv := make([]string, 0, len(l.args)+1)
	for _, s := range append([]string{l.program}, l.args...) {
		argv = append(argv, quoteWindows(s))
	}
	values := struct {
		CommandLine, Task, Home, Temp, TaskParent, Program, Control, Gateway string
		Environment                                                          []string
		Timeout                                                              int64 // the container ends the turn as runner.go's own limit does
	}{strings.Join(argv, " "), l.task, l.home, l.temp, filepath.Dir(l.task), l.program, l.control, "http://127.0.0.1:" + strconv.Itoa(l.port),
		l.environment(), TurnTime.Milliseconds()}
	var out bytes.Buffer
	if err := mxcProfile.Execute(&out, values); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (l launch) windowsCommand() (string, []string, error) {
	program, err := mxcProgram()
	if err != nil {
		return "", nil, err
	}
	raw, err := l.windowsConfig()
	if err != nil {
		return "", nil, err
	}
	name := filepath.Join(l.control, "mxc.json")
	if err := os.WriteFile(name, raw, 0600); err != nil {
		return "", nil, err
	} // #nosec G703 -- private service control directory.
	return program, []string{"--config", name}, nil
}

// Quote one argv value for CommandLineToArgvW. No shell interprets this command line.
func quoteWindows(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, c := range s {
		if c == '\\' {
			backslashes++
			continue
		}
		if c == '"' {
			b.WriteString(strings.Repeat("\\", backslashes+1))
		}
		b.WriteString(strings.Repeat("\\", backslashes))
		backslashes = 0
		b.WriteRune(c)
	}
	b.WriteString(strings.Repeat("\\", backslashes*2))
	b.WriteByte('"')
	return b.String()
}
