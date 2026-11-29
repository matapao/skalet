// The engine's two runtimes as the core runs them: Claude Code and Codex where Skalet
// found them (SKALET_CLAUDE_PATH, SKALET_CODEX_PATH), signed in in the folders Skalet handed over (CLAUDE_CONFIG_DIR,
// CODEX_HOME), in Skalet's words; and what the agent is told it is.
import {
  AgentRuntime,
  claudeAgent,
  codexAgent,
  type ClaudeWords,
  type CodexWords,
  type Host,
} from '@skalet/core/runtime';
import type { ClaudeSdk } from './claude-sdk.ts';
import type { Environment } from './environment.ts';
import type { LocalRuntime } from './runtimes.ts';

const SETTINGS = "Skalet's settings, under Runtimes";

/** What the core says in Skalet's words: where the owner finds a runtime, and signs in to it. */
const CLAUDE_WORDS: ClaudeWords = {
  noClaude: `Claude Code isn't on this device, or Skalet hasn't found it: see ${SETTINGS}.`,
  login: `Sign in to Claude Code in ${SETTINGS}, then ask again.`,
};
const CODEX_WORDS: CodexWords = {
  install: `Install it, or show Skalet where it is, in ${SETTINGS}.`,
  login: `Sign in to Codex in ${SETTINGS}, then ask again.`,
  signedOut: 'not signed in',
};

/** The agent's instructions, after its runtime's own. */
export const SYSTEM_PROMPT = [
  "You are the owner's assistant inside Skalet, the host of their web apps on this device.",
  'You act through the skalet tools: apps lists the apps; open_app, start_app, stop_app and restart_app each take',
  "{app}, an app's name or id; set_network takes {on}: true lets devices on this network open the apps meant for",
  'guests, false keeps them out; recent_activity tells what happened lately.',
  'Answer briefly, and say what you did.',
].join(' ');

/** Claude Code and Codex, through the core; one whose folder Skalet didn't hand over can't run, and says so. */
export function localRuntimes(env: Environment, sdk: ClaudeSdk, log: (line: string) => void): LocalRuntime[] {
  const host: Host = { client: { name: 'skalet', version: env.version }, mark: (vars) => vars };
  const claude: LocalRuntime = env.claudeHome
    ? {
        id: 'claude-code',
        name: 'Claude Code',
        signIn: CLAUDE_WORDS.login,
        prepare: async (signal) => {
          if (await sdk.ready(signal)) log("Fetched Claude Code's SDK from the npm registry: it matched the lockfile.");
        },
        runtime: new AgentRuntime(
          claudeAgent({ claude: () => process.env.SKALET_CLAUDE_PATH ?? null, words: CLAUDE_WORDS }),
          host,
          { inference: env.inference['claude-code'] },
        ),
      }
    : {
        id: 'claude-code',
        name: 'Claude Code',
        signIn: CLAUDE_WORDS.login,
        unavailable: "Skalet didn't hand Claude Code's folder to its engine.",
      };
  const codex: LocalRuntime = env.codexHome
    ? {
        id: 'codex',
        name: 'Codex',
        signIn: CODEX_WORDS.login,
        runtime: new AgentRuntime(
          codexAgent({ codex: () => process.env.SKALET_CODEX_PATH ?? null, home: env.codexHome, words: CODEX_WORDS }),
          host,
          { inference: env.inference.codex },
        ),
      }
    : {
        id: 'codex',
        name: 'Codex',
        signIn: CODEX_WORDS.login,
        unavailable: "Skalet didn't hand Codex's folder to its engine.",
      };
  return [claude, codex];
}
