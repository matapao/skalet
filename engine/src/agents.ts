// The engine's two harnesses as Celler runs them, as docs/plan/harnesses.md §5 says: Claude Code and Codex where Skalet
// found them (SKALET_CLAUDE_PATH, SKALET_CODEX_PATH), signed in in the folders Skalet handed over (CLAUDE_CONFIG_DIR,
// CODEX_HOME), in Skalet's words; and what the agent is told it is.
import { AgentRuntime, claudeAgent, codexAgent, type ClaudeWords, type CodexWords, type Host } from 'celler/harness';
import type { ClaudeSdk } from './claude-sdk.ts';
import type { Environment } from './environment.ts';
import type { Harness } from './harnesses.ts';

const SETTINGS = "Skalet's settings, under Harnesses";

/** What Celler says in Skalet's words: where the owner finds a harness, and signs in to it. */
const CLAUDE_WORDS: ClaudeWords = {
  noClaude: `Claude Code isn't on this device, or Skalet hasn't found it: see ${SETTINGS}.`,
  login: `Sign in to Claude Code in ${SETTINGS}, then ask again.`,
};
const CODEX_WORDS: CodexWords = {
  install: `Install it, or show Skalet where it is, in ${SETTINGS}.`,
  login: `Sign in to Codex in ${SETTINGS}, then ask again.`,
  signedOut: 'not signed in',
};

/** The agent's instructions, after its harness's own. */
export const SYSTEM_PROMPT = [
  "You are the owner's assistant inside Skalet, the host of their web apps on this device.",
  'You act through the skalet tools: apps lists the apps; open_app, start_app, stop_app and restart_app each take',
  "{app}, an app's name or id; set_network takes {on}: true lets devices on this network open the apps meant for",
  'guests, false keeps them out; recent_activity tells what happened lately.',
  'Answer briefly, and say what you did.',
].join(' ');

/** Claude Code and Codex, through Celler; one whose folder Skalet didn't hand over can't run, and says so. */
export function localHarnesses(env: Environment, sdk: ClaudeSdk, log: (line: string) => void): Harness[] {
  const host: Host = { client: { name: 'skalet', version: env.version }, mark: (vars) => vars };
  const claude: Harness = env.claudeHome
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
        ),
      }
    : {
        id: 'claude-code',
        name: 'Claude Code',
        signIn: CLAUDE_WORDS.login,
        unavailable: "Skalet didn't hand Claude Code's folder to its engine.",
      };
  const codex: Harness = env.codexHome
    ? {
        id: 'codex',
        name: 'Codex',
        signIn: CODEX_WORDS.login,
        runtime: new AgentRuntime(
          codexAgent({ codex: () => process.env.SKALET_CODEX_PATH ?? null, home: env.codexHome, words: CODEX_WORDS }),
          host,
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
