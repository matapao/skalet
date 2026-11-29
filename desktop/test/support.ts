// What the shell's tests share: folders of their own for everything the shell and Skalet write, so the person's data
// folder, account folder and the shell's own profile stay as they are; the environment to start them with; an app's
// own page on loopback; and small waits.
import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';

export type Folders = {
  root: string;
  data: string;
  account: string;
  profile: string;
  home: string;
  /** Where a test's own Skalet service announces its launcher (SKALET_DESKTOP_TEST_ANNOUNCE): none, unless a test
   *  starts one there, so the shell never meets a real service on this computer. */
  announced: string;
};

/** The test's own folders. The profile holds the person's choice to run Skalet as themselves, as the shell asks it
 *  once (service.ts), so the shell starts Skalet as `serve --as-me` without asking. */
export function folders(prefix: string): Folders {
  const root = mkdtempSync(path.join(tmpdir(), prefix));
  const named = (name: string) => path.join(root, name);
  const made = {
    root,
    data: named('data'),
    account: named('account'),
    profile: named('profile'),
    home: named('home'),
    announced: named('announced-launcher'),
  };
  mkdirSync(made.home);
  mkdirSync(made.profile);
  writeFileSync(path.join(made.profile, 'skalet-user.json'), JSON.stringify({ choice: 'as-me', at: 'test' }));
  return made;
}

export function removeFolders(made: Folders) {
  rmSync(made.root, { recursive: true, force: true, maxRetries: 3 });
}

/** This process's environment without what changes how Electron and Skalet run: ELECTRON_RUN_AS_NODE (a terminal can
 *  pass it on, and Electron started with it runs as plain Node) and every SKALET_ setting. */
export function cleanEnv(): Record<string, string> {
  return Object.fromEntries(
    Object.entries(process.env).filter(
      (entry): entry is [string, string] =>
        entry[0] !== 'ELECTRON_RUN_AS_NODE' && !entry[0].startsWith('SKALET_') && typeof entry[1] === 'string',
    ),
  );
}

/** The environment the shell is launched with: with every folder the test's own. */
export function launchEnv(made: Folders): Record<string, string> {
  return {
    ...cleanEnv(),
    HOME: made.home,
    SKALET_DATA: made.data,
    SKALET_ACCOUNT_DIR: made.account,
    SKALET_DESKTOP_DATA: made.profile,
    SKALET_DESKTOP_TEST_ANNOUNCE: made.announced,
  };
}

/** The Skalet that owns a data folder, as its claim names it, once it listens. */
export function claim(data: string): { pid: number; port: number } | undefined {
  try {
    const owner = JSON.parse(readFileSync(path.join(data, 'service.json'), 'utf8')) as { pid: number; port: number };
    return owner.port ? owner : undefined;
  } catch {
    return undefined;
  }
}

export function alive(pid: number) {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

/** The program a process runs, with its arguments, and its parent, as ps says. */
export function processOf(pid: number): { parent: number; command: string } {
  const [parent = '', command = ''] = execFileSync('ps', ['-o', 'ppid=', '-o', 'command=', '-p', String(pid)], {
    encoding: 'utf8',
  })
    .trim()
    .split(/(?<=^\d+)\s+/);
  return { parent: Number(parent), command };
}

/** A page of an app's own, on a loopback origin of its own, as an app's listener serves one. */
export async function serveApp(): Promise<{ url: string; close(): Promise<void> }> {
  const server = createServer((_request, response) => {
    response.writeHead(200, { 'content-type': 'text/html; charset=utf-8' });
    response.end("<!doctype html><title>An app</title><p>An app's own page.</p>");
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const address = server.address();
  const port = address && typeof address === 'object' ? address.port : 0;
  return {
    url: `http://127.0.0.1:${port}/`,
    close: () =>
      new Promise((resolve) => {
        server.closeAllConnections();
        server.close(() => resolve());
      }),
  };
}

export const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

export async function until<T>(check: () => T | Promise<T>, what: string, ms = 30_000): Promise<NonNullable<T>> {
  const end = Date.now() + ms;
  for (;;) {
    const value = await check();
    if (value) return value;
    if (Date.now() > end) throw new Error(`Timed out waiting for ${what}.`);
    await sleep(100);
  }
}
