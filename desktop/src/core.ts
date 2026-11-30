// Skalet's core as the shell runs it: the skalet binary, as `skalet serve`, with its stdin a pipe the shell holds open.
// SKALET_EXIT_WITH_STDIN=1 makes Skalet end when that pipe closes, so it never outlives the shell, even one that was
// killed. SKALET_NODE and SKALET_NODE_ELECTRON=1 give it the shell's own Electron to run Node apps on, as Node
// (ELECTRON_RUN_AS_NODE). Its first JSON line on stdout is its start-up line (start.ts): a Skalet that started, which
// the shell owns and stops as it quits, or the one that already owns the data folder, which the shell opens and leaves
// running. Its other output passes through. This module has no Electron import, so its tests run on plain Node.
import { spawn } from 'node:child_process';
import { createInterface } from 'node:readline';
import { readStart, type Start } from './start.js';

/** How long Skalet may take to print its start-up line, on a slow first start. */
const START_TIMEOUT_MS = 60_000;
/** How long a stopping Skalet may take before it is killed: as long as Skalet gives its apps. */
const GRACE_MS = 10_000;
/** How long quitting waits for Skalet's health. */
const HEALTH_TIMEOUT_MS = 2000;
/** How much of Skalet's latest stderr is kept, to say why it did not start. */
const ERRORS_KEPT = 4000;

export type Core = {
  /** The launcher's origin, such as http://127.0.0.1:4100. */
  launcher: string;
  /** Whether this shell started it. A Skalet that already owned the data folder is left running, and so is one on
   *  another computer (remote.ts). */
  owned: boolean;
  /** For a Skalet on another computer: the proxy every request goes through (remote.ts). */
  proxy?: string;
  /** For a Skalet on another computer that runs as its own user: the person's owner's token there, given over their
   *  SSH (skalet owner-token), and sent only while that launcher proves it holds its hash (service.ts). */
  ownerToken?: string;
  /** Ends a Skalet this shell started: SIGTERM, then SIGKILL if it is still running after the grace period. */
  stop(): Promise<void>;
};

export type CoreOptions = {
  /** The skalet binary. */
  binary: string;
  /** The program Skalet runs Node apps on: the shell's own Electron, as Node. */
  node: string;
  /** The person chose to run Skalet as themselves (service.ts): `serve --as-me`, which Skalet logs at every start. */
  asMe?: boolean;
  env?: NodeJS.ProcessEnv;
  /** How long Skalet may take to print its start-up line. */
  startTimeoutMs?: number;
  /** How long a stopping Skalet may take before it is killed. */
  graceMs?: number;
  /** A Skalet this shell started ended without stop(): its exit code, or the signal that ended it. */
  onExit?: (code: number | null, signal: NodeJS.Signals | null) => void;
};

/** A line of output that is a JSON object; the first one is the start-up line. */
function jsonObject(line: string): object | undefined {
  try {
    const value: unknown = JSON.parse(line);
    return value !== null && typeof value === 'object' && !Array.isArray(value) ? value : undefined;
  } catch {
    return undefined;
  }
}

export function startCore(options: CoreOptions): Promise<Core> {
  const { binary, node, env = process.env, startTimeoutMs = START_TIMEOUT_MS, graceMs = GRACE_MS, onExit } = options;
  const child = spawn(binary, options.asMe ? ['serve', '--as-me'] : ['serve'], {
    env: { ...env, SKALET_EXIT_WITH_STDIN: '1', SKALET_NODE: node, SKALET_NODE_ELECTRON: '1' },
    stdio: ['pipe', 'pipe', 'pipe'],
    windowsHide: true,
  });
  // The shell never writes to Skalet's stdin: it only holds it open, for as long as the shell runs.
  child.stdin.on('error', () => undefined);
  const exited = new Promise<void>((resolve) => child.once('exit', () => resolve()));
  const running = () => child.exitCode === null && child.signalCode === null;
  let stopping = false;
  let owned = false;
  let errors = '';
  child.stderr.setEncoding('utf8');
  child.stderr.on('data', (text: string) => {
    process.stderr.write(text);
    errors = (errors + text).slice(-ERRORS_KEPT);
  });

  const stop = async () => {
    if (!owned || !running()) return;
    stopping = true;
    // Windows has no SIGTERM, only termination: there Skalet ends as gracefully when its stdin closes.
    if (process.platform === 'win32') child.stdin.end();
    else child.kill('SIGTERM');
    const kill = setTimeout(() => {
      if (running()) child.kill('SIGKILL');
    }, graceMs);
    await exited;
    clearTimeout(kill);
  };

  return new Promise<Core>((resolve, reject) => {
    let settled = false;
    const fail = (message: string) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      if (running()) child.kill('SIGKILL');
      reject(new Error(message));
    };
    const timer = setTimeout(
      () => fail(`Skalet did not start within ${startTimeoutMs / 1000} seconds.`),
      startTimeoutMs,
    );
    createInterface({ input: child.stdout }).on('line', (line) => {
      const value = settled ? undefined : jsonObject(line);
      if (!value) {
        process.stdout.write(line + '\n');
        return;
      }
      let start: Start;
      try {
        start = readStart(value);
      } catch (error) {
        fail(`Skalet's start-up line is not one this shell reads: ${(error as Error).message}.`);
        return;
      }
      settled = true;
      clearTimeout(timer);
      owned = !start.existing;
      resolve({ launcher: start.launcher, owned, stop });
    });
    child.once('error', (error) => fail(`Skalet could not start: ${error.message}`));
    // 'close' comes after the last line of its output, which 'exit' can overtake.
    child.once('close', (code, signal) => {
      const last = errors.trim().split('\n').at(-1);
      fail(last || `Skalet stopped as it started (${signal ?? `exit code ${code}`}).`);
      if (owned && !stopping) onExit?.(code, signal);
    });
  });
}

/** Whether the shell may quit now: at once on a signal, or for a Skalet it didn't start or whose apps are not busy;
 *  else as the person answers when asked. */
export async function mayQuit(core: Pick<Core, 'owned' | 'launcher'>, signalled: boolean, ask: () => Promise<boolean>) {
  return signalled || !core.owned || (await busyApps(core.launcher)) === 0 || ask();
}

/** How many apps report work in progress, by the "busy" of the launcher's /api/health (absent: none); 0 when Skalet
 *  can't tell. */
export async function busyApps(launcher: string, timeoutMs = HEALTH_TIMEOUT_MS): Promise<number> {
  try {
    const response = await fetch(launcher + '/api/health', { signal: AbortSignal.timeout(timeoutMs) });
    const { busy } = (await response.json()) as { busy?: unknown };
    return response.ok && typeof busy === 'number' && Number.isInteger(busy) && busy > 0 ? busy : 0;
  } catch {
    return 0;
  }
}
