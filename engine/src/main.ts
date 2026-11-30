// Skalet's engine for its launcher's sidebar: a service Skalet runs as an app of its own, which only Skalet reaches. It
// runs the owner's requests on Claude Code or Codex, the runtimes signed in on this device, through the core (agents.ts),
// each turn in a fresh folder with Skalet's owner tools (turns.ts), over the API in server.ts. It ends when Skalet
// closes its stdin, or on SIGTERM, once its turns are cancelled and their folders gone.
import { join } from 'node:path';
import { localRuntimes, SYSTEM_PROMPT } from './agents.ts';
import { ClaudeSdk } from './claude-sdk.ts';
import { readEnvironment, type Environment } from './environment.ts';
import { oneLine } from './log.ts';
import { Runtimes } from './runtimes.ts';
import { engineServer } from './server.ts';
import { Turns } from './turns.ts';

/** How long the engine takes to end: under Skalet's grace for a service (10 s), after which Skalet ends it itself. */
const CLOSE_MS = 8000;

const log = (line: string) => console.error(oneLine(line));

let env: Environment;
try {
  env = readEnvironment(process.env);
} catch (err) {
  log(err instanceof Error ? err.message : String(err));
  process.exit(1);
}

const sdk = new ClaudeSdk(join(env.privateFolder, 'claude-agent-sdk'));
const runtimes = new Runtimes(localRuntimes(env, sdk, log));
const turns = new Turns({
  runtimes,
  folder: join(env.privateFolder, 'turns'),
  tools: env.tools,
  systemPrompt: SYSTEM_PROMPT,
  log,
});
await turns.clearLeftovers();
const server = engineServer({ token: env.proxyToken, runtimes, turns, log });
// Skalet restarts a service that ends this way, after its backoff.
server.on('error', (err) => {
  log(`Skalet's engine can't listen on ${env.host}:${env.port}: ${err.message}`);
  process.exit(1);
});
server.listen(env.port, env.host, () => log(`Skalet's engine ${env.version} listens on ${env.host}:${env.port}.`));

let closing = false;
/** Ends the engine: no new requests, its turns cancelled and their folders gone, or CLOSE_MS passed. */
function close(): void {
  if (closing) return;
  closing = true;
  server.close();
  setTimeout(() => process.exit(0), CLOSE_MS).unref();
  void turns.close().finally(() => process.exit(0));
}
process.on('SIGTERM', close);
process.on('SIGINT', close);
if (env.exitWithStdin) {
  process.stdin.on('data', () => undefined);
  process.stdin.on('end', close);
}
