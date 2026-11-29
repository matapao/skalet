// For the contract tests: a real Skalet, built from this checkout into a temporary folder, started on free ports with
// data and account folders of its own, and apps installed into it through the launcher's API. It stops when the test
// ends: closing its stdin ends it (SKALET_EXIT_WITH_STDIN), even when the test is killed.
import { execFile, spawn } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { createInterface } from 'node:readline';
import { promisify } from 'node:util';

const repo = path.resolve(import.meta.dirname, '..', '..');

export interface Listener {
  readonly name: string;
  readonly audience: string;
  readonly url: string | null;
}

export interface Skalet {
  /** The launcher's address, http://127.0.0.1:<port>. */
  readonly launcher: string;
  /** The skalet binary it runs, and its data folder, for the commands that take one (--data). */
  readonly binary: string;
  readonly data: string;
  /** Installs the app in a folder, of this repository or absolute; returns its listeners. */
  install(folder: string): Promise<readonly Listener[]>;
  /** null while it runs; once it has exited, how, with the end of what it wrote on stderr. */
  exited(): string | null;
  stop(): Promise<void>;
}

export async function startSkalet(): Promise<Skalet> {
  const root = mkdtempSync(path.join(tmpdir(), 'skalet-scenarios-'));
  const binary = path.join(root, process.platform === 'win32' ? 'skalet.exe' : 'skalet');
  await promisify(execFile)('go', ['build', '-o', binary, './cmd/skalet'], { cwd: repo });
  const env = {
    ...process.env,
    SKALET_DATA: path.join(root, 'data'),
    SKALET_ACCOUNT_DIR: path.join(root, 'account'),
    SKALET_EXIT_WITH_STDIN: '1',
  };
  // --as-me: a test's Skalet runs as the person running the tests, by the choice Skalet logs.
  const child = spawn(binary, ['serve', '--as-me', '--port', '0', '--door-port', '0'], {
    env,
    stdio: ['pipe', 'pipe', 'pipe'],
  });
  const log: string[] = [];
  child.stderr.on('data', (chunk: Buffer) => log.push(chunk.toString()));
  const lines = createInterface({ input: child.stdout });
  const first = await new Promise<string>((resolve, reject) => {
    lines.once('line', resolve);
    child.once('exit', (code) => reject(new Error('Skalet exited (' + String(code) + '): ' + log.join(''))));
  });
  const started = JSON.parse(first) as { launcher: string };
  let ended: string | null = null;
  const exited = new Promise<void>((resolve) =>
    child.once('exit', (code, signal) => {
      ended = 'Skalet exited (' + String(code ?? signal) + '): ' + log.join('').slice(-2000);
      resolve();
    }),
  );
  return {
    launcher: started.launcher,
    binary,
    data: env.SKALET_DATA,
    async install(folder) {
      // Node's fetch says Sec-Fetch-Mode, as a browser does: the launcher wants an Origin of its own beside it.
      const response = await fetch(started.launcher + '/api/apps', {
        method: 'POST',
        headers: { 'content-type': 'application/json', origin: started.launcher },
        body: JSON.stringify({ source: path.resolve(repo, folder) }),
      });
      const body = (await response.json()) as { listeners?: Listener[]; error?: string };
      if (response.status !== 201 || !body.listeners) {
        throw new Error('Installing ' + folder + ': ' + response.status + ' ' + (body.error ?? ''));
      }
      return body.listeners;
    },
    exited: () => ended,
    async stop() {
      child.stdin.end();
      const timer = setTimeout(() => child.kill(), 5000);
      await exited;
      clearTimeout(timer);
      rmSync(root, { recursive: true, force: true });
    },
  };
}
