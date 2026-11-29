# Running agents: `@skalet/core/runtime`

`@skalet/core/runtime` (also `skalet/core/runtime`) runs Claude Code and Codex for the core: each run in a sandbox of
the agent's own, with the run's MCP server as its tools.

## The runtimes

```js
import { AgentRuntime, claudeAgent, codexAgent, runtimePlatform } from '@skalet/core/runtime';
import { skaletApp } from 'skalet';

const skalet = skaletApp();
const host = { client: { name: 'notes', version: skalet.version }, mark: (env) => ({ ...env, NOTES_RUN: '1' }) };
const runtimes = {
  claude: new AgentRuntime(claudeAgent, host, { inference: skalet.inference('claude-code') }),
  codex: new AgentRuntime(codexAgent, host, { inference: skalet.inference('codex') }),
};
const platform = runtimePlatform({
  server: 'notes',                                   // the name the agent knows the run's MCP server by
  runtime: (run) => runtimes[run.profile],           // by the cell's profile
  allowed: (run, id) => true,                        // the host's live policy, asked on every listing and call
  spec: (run) => ({ prompt: String(run.input), model: 'balanced', sessionId: '', resume: false,
    purpose: 'work', timeoutMs: 10 * 60_000 }),
});
```

- **Sign-in is the agent's own.** Each runtime uses the folder Skalet handed the app (`skaletApp().runtime(id)`), where
  the person signed it in with its own login, in skalet.app. Never sign an agent in, set a key for it, or copy its
  sign-in. `runtime.health(deep)` says whether it is found, new enough and signed in.
- **Its sandbox, or no run.** Each agent runs with its own sandbox settings: its commands reach no network, write only in
  the run's folder, and read nothing of the person's. Where that sandbox can't start, the run is refused: the core never
  runs an agent unsandboxed. An environment (a container, a VM) gives the sandbox what it needs; the core doesn't relax.
- **A run's purpose.** `work`: its own tools in its folder and the run's MCP tools. `read`: the same, writing nothing.
  `inference`: no tools at all, a model-only decision.
- **A run's model.** `model` is a tier (`fast`, `balanced`, `strong`) or a model id. The agents' versions are pinned by
  the core; an agent updated is a new core.

## Inference per run

When the owner allowed an app's runtime models of their inference endpoints (the SDK skill), give the runtime that set
as `inference`. A run then names one of them in its spec's `inference`, or gets the runtime's default; one not in the
set is refused with the reason. The core applies it only through the agent's own documented settings:

- **Claude Code** speaks Anthropic Messages: its `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN` (the endpoint's key, or a
  placeholder for one without) and model variables, the model's context window, and no headers or betas a local server
  refuses. Anthropic supports Claude Code on Claude models only: a choice of another model carries `supported: false`
  ("Not supported by Anthropic") and still runs.
- **Codex** speaks OpenAI Responses: a provider of the host's naming (`wire_api = "responses"`) at the endpoint's
  `/v1`, its key through `env_key`, which Codex's own commands never get.

With no choice, nothing changes: Claude through Claude Code's own sign-in, OpenAI through Codex's. A key reaches only the
agent's own client: never the run's commands, a page, a log or the data folder.
