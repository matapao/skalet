# Harness accounts

Part of [the plan](../plan.md) (§7). Skalet keeps people signed in to Claude Code and Codex, and does nothing more.

## 1. Finding

As Celler's `findProgram`, so both find the same program. A contract test runs the two on the same fake folders.
- Search order: the path the owner chose (`programs.json`); then where each installer puts it (`~/.local/bin`,
  `/opt/homebrew/bin`, `/usr/local/bin`, `/home/linuxbrew/.linuxbrew/bin`); then PATH's absolute entries.
- On Windows the installer places are `~\.local\bin\claude.exe`,
  `%LOCALAPPDATA%\Programs\OpenAI\Codex\bin\codex.exe`, and npm's `.cmd` shims.
- A program counts when its `--version` says so: `(Claude Code)`, or `codex …`.

## 2. Status

The checks run in a clean environment: the folder variables set, and each agent's own credential variables removed.
Celler's `OWN_SIGN_IN` and `CODEX_OWN_SIGN_IN` list those, and Celler's `agentEnv` drops a few more.
- Claude Code: `claude auth status --json`, at any exit code; its `loggedIn` says it.
- Codex: `codex login status`, where exit 0 means signed in.

## 3. Signing in

Owner only, one at a time per harness, ended after Celler's sign-in time (`loginMs`):

| Harness | Command | Skalet shows |
| --- | --- | --- |
| Claude Code | `claude auth login --claudeai` | the https page it prints (refused if it carries a user or password), and a box whose code goes to its stdin |
| Codex, on this device | `codex login` | its page |
| Codex, from another device (a box with no screen) | `codex login --device-auth` | the page and the one-time code it prints (Celler's `CODEX_USER_CODE`) |

## 4. Folders

As the plan's §5.2: `harnesses/claude/` and `harnesses/codex/` in the account folder, private to this user. Before a
check or a sign-in, Skalet rewrites `config.toml` as Celler's `CODEX_HOME_CONFIG` if it differs. Celler's
`codexAgent` writes the same file.

## 5. Hand-over

Only to the service processes of apps whose manifest lists the harness. Skalet also removes any `CLAUDE_CONFIG_DIR` or
`CODEX_HOME` it inherited.

| Harness | Variables |
| --- | --- |
| `claude-code` | `CLAUDE_CONFIG_DIR`, and `SKALET_CLAUDE_PATH` when found |
| `codex` | `CODEX_HOME`, and `SKALET_CODEX_PATH` when found |

In the app, with Celler 0.7.0 as it is:

```ts
const claude = claudeAgent({ claude: () => process.env.SKALET_CLAUDE_PATH ?? null, words });
const codex = codexAgent({ codex: () => process.env.SKALET_CODEX_PATH ?? null, home: process.env.CODEX_HOME!, words });
```

Claude's folder reaches Celler through `process.env.CLAUDE_CONFIG_DIR`. Celler keeps runs out of it (`places.ts`) and
passes it to Claude Code. `docs/migration.md` will say that Celler needs no change.

## 6. Raw use and Celler side by side

- Skalet configures nothing. An app that runs `claude` or `codex` itself gets the harness as it comes, with its own
  defaults. Celler's role is to configure each run.
- Celler's runs load no settings files from these shared folders: Claude's `settingSources: []` with
  `strictMcpConfig`, and Codex's `config.toml` rewritten before every run, its settings passed as `--config`.
- So the hooks or MCP servers one app's raw use writes there never reach another app's Celler runs. They do reach
  other apps' raw use (the plan's risk 6).

## 7. Never

No credentials in web content (the accounts API returns status, pages and codes, never tokens), for guests, in app
data folders, in logs, or in the repo (tests use fake programs, as Zirbel's do).

## 8. Later (decided, plan §14)

- **Installing a missing harness** (question 9). For now the accounts page says a harness is missing and links to its
  maker's install page. Later the owner presses Install there. An app can then ask over the local socket
  (`harness.request`); the request shows on the accounts page, and the owner decides. Celler's host app would ask when
  Celler's health reports `fix: 'find'`, and ask for a sign-in on `fix: 'login'`.
- **One Claude Agent SDK per device** (question 10). No package may bundle the SDK, so Zirbel's `claude-sdk.ts` fetches
  it, checks it against the lockfile's hash, and keeps it. For now each app does that itself, in
  `SKALET_APP_PRIVATE`. Later Skalet could do it once for every app, as `harness.sdk {name, version, integrity}`
  returning its folder.
- **The kickoff's open question.** Apps share one Claude config folder, so every app's Claude Code sessions land in it.
  Codex's rollouts land in its shared home the same way. Noted, not solved.
