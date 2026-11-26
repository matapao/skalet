package apps

import (
	"context"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// kept is what an app's service keeps of Skalet's own environment: what programs need to start and reach the
// network, as Celler's KEPT list has it, and nothing else. A key or token in the owner's shell never reaches an app.
var kept = []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "LANG", "LANGUAGE", "TERM", "TZ", "HTTPS_PROXY",
	"HTTP_PROXY", "NO_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "no_proxy", "all_proxy", "NODE_EXTRA_CA_CERTS",
	"SSL_CERT_FILE", "SSL_CERT_DIR"}

var keptOnWindows = []string{"SystemRoot", "SYSTEMROOT", "windir", "ComSpec", "PATHEXT", "SystemDrive", "USERPROFILE",
	"HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "ProgramData", "ProgramFiles", "ProgramFiles(x86)",
	"ProgramW6432", "CommonProgramFiles", "CommonProgramFiles(x86)", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE",
	"OS", "USERNAME", "USERDOMAIN", "COMPUTERNAME"}

// envName is a listener's name as a variable has it: my-pages is MY_PAGES.
func envName(listener string) string { return strings.ToUpper(strings.ReplaceAll(listener, "-", "_")) }

// environment is an app's whole environment (docs/plan/manifest.md §3): Skalet's kept variables, then Skalet's own,
// then what the harness hand-over and Spaces add.
func (a *App) environment(ctx context.Context, backends map[string]int, token string, extra map[string]string) []string {
	vars := map[string]string{}
	names := kept
	if runtime.GOOS == "windows" {
		names = append(append([]string{}, kept...), keptOnWindows...)
	}
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			vars[name] = value
		}
	}
	for _, pair := range os.Environ() {
		if name, value, ok := strings.Cut(pair, "="); ok && strings.HasPrefix(name, "LC_") {
			vars[name] = value
		}
	}
	m := a.Manifest
	own := map[string]string{
		"SKALET_VERSION":         a.m.o.Version,
		"SKALET_APP_ID":          m.ID,
		"SKALET_APP_VERSION":     m.Version,
		"SKALET_APP_DIR":         a.Dir,
		"SKALET_APP_DATA":        a.m.o.Data.AppData(m.ID),
		"SKALET_APP_PRIVATE":     a.m.o.Account.AppPrivate(m.ID),
		"SKALET_PROXY_TOKEN":     token,
		"SKALET_PLATFORM":        a.m.device(ctx).Platform,
		"SKALET_MEMORY_MB":       strconv.Itoa(a.m.device(ctx).MemoryMB),
		"SKALET_EXIT_WITH_STDIN": "1",
	}
	for name, port := range backends {
		own["SKALET_LISTEN_"+envName(name)] = "127.0.0.1:" + strconv.Itoa(port)
		own["SKALET_URL_"+envName(name)] = a.ListenerURL(name, "")
	}
	for name, value := range own {
		vars[name] = value
	}
	for name, value := range extra {
		vars[name] = value
	}
	env := make([]string, 0, len(vars))
	for name, value := range vars {
		env = append(env, name+"="+value)
	}
	sort.Strings(env)
	return env
}
