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

// AppData is an app's own data (its pages' state), kept across updates.
func (d Data) AppData(id string) string { return filepath.Join(string(d), "app-data", id) }

// RemovedData holds the data of removed apps, unless they were removed with --purge.
func (d Data) RemovedData() string { return filepath.Join(string(d), "removed-app-data") }

// Logs holds skalet.log.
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

// AppPrivate is where an earlier Skalet kept an app's private files, its credentials among them: no app has one now,
// and removing the app with its data removes it too.
func (a Account) AppPrivate(id string) string { return filepath.Join(string(a), "apps", id) }
