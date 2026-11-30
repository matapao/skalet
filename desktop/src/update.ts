// Skalet's program kept as new as the shell's, with no password: Skalet's install gives the program it runs from to
// its owner, the person (`skalet system install`), so the shell, theirs, may replace it. Once attached to Skalet as
// its owner, the shell compares Skalet's version (its health's) with its own skalet's (`skalet version`): a newer
// one, or the same version with other bytes (a build of its own), goes in beside the program and is renamed over it,
// and Skalet is asked to start again from it (POST /api/owner/restart), then waited for under a boot of its own. Never
// an older one. A program the person can't write (an install from before) is left as it is, and said in the log: the
// next "Finish Installing Skalet…" brings it up to date. No Electron import.
import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { constants } from 'node:fs';
import { access, chmod, copyFile, readFile, rename, rm } from 'node:fs/promises';
import path from 'node:path';
import { readHealth, RESTART_PATH, type Fetch, type OwnerOrigins } from './service.js';

/** How long `skalet version` may take. */
const VERSION_MS = 10_000;

/** A skalet's version, as `skalet version` prints it. */
export function skaletVersion(binary: string): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(binary, ['version'], { timeout: VERSION_MS, windowsHide: true }, (error, stdout) => {
      if (error) reject(new Error(`${binary} version: ${error.message}`));
      else resolve(stdout.trim().split(/\r?\n/)[0] ?? '');
    });
  });
}

/** Where Skalet's install keeps the program it runs from, on each system (internal/system's layout). */
export function programPath(platform: NodeJS.Platform, env: Readonly<Record<string, string | undefined>>): string {
  if (platform === 'darwin') return '/Library/Application Support/Skalet/bin/skalet';
  if (platform === 'win32') {
    const files = env.ProgramFiles?.includes(':\\') ? env.ProgramFiles.replace(/\\+$/, '') : 'C:\\Program Files';
    return `${files}\\Skalet\\skalet.exe`;
  }
  return '/usr/local/lib/skalet/skalet';
}

/** A version's numbers (1.2.3, before any -suffix), or undefined for one that has none. */
function numbers(version: string): number[] | undefined {
  const match = /^v?(\d+(?:\.\d+)*)/.exec(version.trim());
  return match?.[1]?.split('.').map(Number);
}

/** Which version is newer: above 0 for a, below for b, 0 for the same numbers (or none to compare). */
export function compareVersions(a: string, b: string): number {
  const [x, y] = [numbers(a), numbers(b)];
  if (!x || !y) return 0;
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const difference = (x[i] ?? 0) - (y[i] ?? 0);
    if (difference !== 0) return Math.sign(difference);
  }
  return 0;
}

export type Update = 'current' | 'updated' | 'skipped' | 'failed';

/** What an update takes: the two programs and Skalet's version, and the ways it reads, writes and asks. */
export type UpdateDeps = {
  platform: NodeJS.Platform;
  /** The shell's own skalet, and the program Skalet runs from. */
  binary: string;
  program: string;
  /** The version Skalet answers with now, and its boot. */
  running: { version: string; boot: string };
  /** The shell's skalet's version, as `skalet version` prints it. */
  version: (binary: string) => Promise<string>;
  /** Asks Skalet to start again from its program: whether it took the request. */
  restart: () => Promise<boolean>;
  /** The boot of the Skalet that answers now, if one does. */
  boot: () => Promise<string | undefined>;
  log: (message: string) => void;
  wait?: (ms: number) => Promise<void>;
  now?: () => number;
  /** How long Skalet may take to answer again. */
  restartMs?: number;
};

/** A file's SHA-256, or undefined where it can't be read. */
export async function fileHash(file: string): Promise<string | undefined> {
  try {
    return createHash('sha256')
      .update(await readFile(file))
      .digest('hex');
  } catch {
    return undefined;
  }
}

/** Whether the shell may replace the program: the folder that holds it is the person's to write. */
export async function writable(program: string): Promise<boolean> {
  try {
    await access(path.dirname(program), constants.W_OK);
    await access(program, constants.W_OK);
    return true;
  } catch {
    return false;
  }
}

/** Puts binary in place of program: copied beside it, made runnable, and renamed over it. Windows keeps a running
 *  program's file open, but lets it be renamed: the old one goes aside first, and is taken away when it can be. */
export async function replaceProgram(binary: string, program: string, platform: NodeJS.Platform) {
  const next = program + '.new';
  await copyFile(binary, next);
  await chmod(next, 0o755);
  if (platform === 'win32') {
    await rm(program + '.old', { force: true }).catch(() => undefined);
    await rename(program, program + '.old').catch(() => undefined);
  }
  await rename(next, program);
}

/** How long Skalet may take to stop and answer again from its new program. */
const RESTART_MS = 30_000;
const POLL_MS = 250;

const pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/** Brings Skalet's program up to the shell's, and Skalet up again on it: what it did. */
export async function updateProgram(deps: UpdateDeps): Promise<Update> {
  const ours = (await deps.version(deps.binary)).trim();
  const order = compareVersions(ours, deps.running.version);
  if (order < 0) return 'current';
  if (order === 0) {
    const [mine, theirs] = await Promise.all([fileHash(deps.binary), fileHash(deps.program)]);
    if (mine === undefined || mine === theirs) return 'current';
  }
  if (!(await writable(deps.program))) {
    deps.log(`Skalet ${deps.running.version} runs from ${deps.program}, which this app can't replace with ${ours}`);
    return 'skipped';
  }
  try {
    await replaceProgram(deps.binary, deps.program, deps.platform);
  } catch (error) {
    deps.log(`${deps.program} wasn't replaced: ${(error as Error).message}`);
    return 'failed';
  }
  if (!(await deps.restart())) {
    deps.log('Skalet was updated, but it refused to start again now; it runs the new version from its next start');
    return 'failed';
  }
  const wait = deps.wait ?? pause;
  const now = deps.now ?? Date.now;
  const end = now() + (deps.restartMs ?? RESTART_MS);
  while (now() <= end) {
    const boot = await deps.boot();
    if (boot !== undefined && boot !== deps.running.boot) return 'updated';
    await wait(POLL_MS);
  }
  deps.log(`Skalet didn't answer again within ${String((deps.restartMs ?? RESTART_MS) / 1000)} s of its update`);
  return 'failed';
}

/** What keeping Skalet at launcher up to date takes: the shell's skalet, and its owner's way to ask Skalet. */
export type Keeping = {
  launcher: string;
  owner: OwnerOrigins;
  fetch: Fetch;
  binary: string;
  platform: NodeJS.Platform;
  env: Readonly<Record<string, string | undefined>>;
  log: (message: string) => void;
  /** The program Skalet runs from, where it isn't where the install keeps it (programPath): a test's own. */
  program?: string;
};

/** Brings the Skalet the shell is attached to, as its owner, up to the shell's own skalet (updateProgram). */
export async function keepUpdated(keeping: Keeping): Promise<Update> {
  const { launcher, owner } = keeping;
  const health = await readHealth(launcher);
  if (!health) return 'current';
  return updateProgram({
    platform: keeping.platform,
    binary: keeping.binary,
    program: keeping.program ?? programPath(keeping.platform, keeping.env),
    running: { version: health.skalet, boot: health.boot },
    version: skaletVersion,
    restart: async () => {
      const url = launcher + RESTART_PATH;
      try {
        // Its own origin, as a page of it would send: a request Chromium's network stack marks with Sec-Fetch-Mode
        // and no Origin is refused as a browser's from elsewhere (internal/web's CheckOrigin).
        const response = await keeping.fetch(url, {
          method: 'POST',
          headers: await owner.headers(url, { Origin: launcher }),
          redirect: 'error',
          signal: AbortSignal.timeout(5000),
        });
        return response.status === 202;
      } catch {
        return false;
      }
    },
    boot: async () => (await readHealth(launcher))?.boot,
    log: keeping.log,
  });
}
