package paths

import "path/filepath"

// Data is the data folder's layout.
type Data string

// Claim is the single-instance claim's file.
func (d Data) Claim() string { return filepath.Join(string(d), "service.json") }

// State holds Skalet's own records: apps.json, ports.json, settings.json.
func (d Data) State(name string) string { return filepath.Join(string(d), "state", name) }

// App is an installed version of an app.
func (d Data) App(id, version string) string { return filepath.Join(string(d), "apps", id, version) }

// Apps holds every installed app.
func (d Data) Apps() string { return filepath.Join(string(d), "apps") }

// AppData is an app's own data (SKALET_APP_DATA), kept across updates.
func (d Data) AppData(id string) string { return filepath.Join(string(d), "app-data", id) }

// RemovedData holds the data of removed apps, unless they were removed with --purge.
func (d Data) RemovedData() string { return filepath.Join(string(d), "removed-app-data") }

// Logs holds skalet.log and each app's log.
func (d Data) Logs() string { return filepath.Join(string(d), "logs") }

// Staging holds installs in progress.
func (d Data) Staging() string { return filepath.Join(string(d), "staging") }

// Account is the account folder's layout.
type Account string

// Claude is Claude Code's config folder (CLAUDE_CONFIG_DIR).
func (a Account) Claude() string { return filepath.Join(string(a), "runtimes", "claude") }

// Codex is Codex's home (CODEX_HOME).
func (a Account) Codex() string { return filepath.Join(string(a), "runtimes", "codex") }

// Programs records where the owner showed Skalet a runtime's program.
func (a Account) Programs() string { return filepath.Join(string(a), "runtimes", "programs.json") }

// InferenceKey is the key of an inference endpoint the owner added, one private file each: a credential, so in the
// account folder, never the data folder.
func (a Account) InferenceKey(id string) string {
	return filepath.Join(string(a), "inference", id+".key")
}

// AppPrivate is an app's private folder (SKALET_APP_PRIVATE).
func (a Account) AppPrivate(id string) string { return filepath.Join(string(a), "apps", id) }

// Run holds sockets.
func (a Account) Run() string { return filepath.Join(string(a), "run") }
