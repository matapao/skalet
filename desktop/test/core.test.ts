// Skalet's core as core.ts runs it: with a stand-in for the skalet binary on plain Node (fake-skalet.ts), which does as
// it is told and records how it was started and stopped; and with the real bin/skalet, which ends with a killed shell.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { createInterface } from 'node:readline';
import test from 'node:test';
import { pathToFileURL } from 'node:url';
import { busyApps, mayQuit, startCore, type CoreOptions } from '../src/core.js';
import { alive, claim, cleanEnv, until } from './support.js';

const folder = mkdtempSync(path.join(tmpdir(), 'skalet-desktop-core-'));
test.after(() => rmSync(folder, { recursive: true, force: true }));

const LAUNCHER = 'http://127.0.0.1:41234';
/** What the shell gives Skalet as its Node: its own Electron. */
const NODE = '/Applications/Skalet.app/Contents/MacOS/Skalet';
const CORE = pathToFileURL(path.join(import.meta.dirname, '..', 'src', 'core.js')).href;
const SKALET = path.join(import.meta.dirname, '..', '..', '..', 'bin', 'skalet');
/** The stand-in as a program of its own, as the binary is: a #! line for this Node, which runs fake-skalet.js. */
const FAKE = path.join(folder, 'skalet');
const FAKE_MODULE = pathToFileURL(path.join(import.meta.dirname, 'fake-skalet.js')).href;
writeFileSync(FAKE, `#!${process.execPath}\nimport(${JSON.stringify(FAKE_MODULE)});\n`, { mode: 0o755 });

type Entry = { args?: string[]; pid?: number; exitWithStdin?: string; node?: string; nodeElectron?: string };
let runs = 0;

/** The options that start the stand-in doing what behaviour names, and what it has recorded. */
function fake(behaviour: string): { options: CoreOptions; records: () => Entry[]; pid: () => number } {
  const file = path.join(folder, `${behaviour}-${++runs}.jsonl`);
  const records = () =>
    existsSync(file)
      ? readFileSync(file, 'utf8')
          .trim()
          .split('\n')
          .map((line) => JSON.parse(line) as Entry)
      : [];
  return {
    options: { binary: FAKE, node: NODE, env: { ...cleanEnv(), FAKE_SKALET: behaviour, FAKE_RECORD: file } },
    records,
    pid: () => records()[0]?.pid ?? 0,
  };
}

/** A process's first lines of output: as many as it takes for enough to say so. */
async function firstLines(output: NodeJS.ReadableStream, enough: (seen: string[]) => boolean): Promise<string[]> {
  const seen: string[] = [];
  for await (const line of createInterface({ input: output })) {
    seen.push(line);
    if (enough(seen)) break;
  }
  return seen;
}

test("Skalet starts as `skalet serve`, its stdin held open and the shell's Electron its Node; stop() is SIGTERM", async () => {
  const { options, records, pid } = fake('started');
  const core = await startCore(options);
  assert.deepEqual({ launcher: core.launcher, owned: core.owned }, { launcher: LAUNCHER, owned: true });
  assert.deepEqual(records(), [{ args: ['serve'], pid: pid(), exitWithStdin: '1', node: NODE, nodeElectron: '1' }]);
  assert.ok(alive(pid()), 'it runs on, its stdin open');
  await core.stop();
  assert.ok(!alive(pid()), 'it ended');
  assert.deepEqual(records().slice(1), [{ stopped: 'SIGTERM' }]);
});

test('once the person chose to run Skalet as themselves, it starts as `skalet serve --as-me`', async () => {
  const { options, records } = fake('started');
  const core = await startCore({ ...options, asMe: true });
  assert.deepEqual(records()[0]?.args, ['serve', '--as-me']);
  await core.stop();
});

test('a Skalet that does not stop on SIGTERM is killed after the grace period', async () => {
  const { options, records, pid } = fake('stubborn');
  const core = await startCore({ ...options, graceMs: 300 });
  const before = Date.now();
  await core.stop();
  assert.ok(Date.now() - before >= 250, 'it was given the grace period');
  assert.ok(!alive(pid()), 'it was killed');
  assert.equal(records().length, 1, 'it never stopped of its own accord');
});

test('a Skalet that already owns the data folder is opened and left alone', async () => {
  let exits = 0;
  const { options, records, pid } = fake('existing');
  const core = await startCore({ ...options, onExit: () => exits++ });
  assert.deepEqual({ launcher: core.launcher, owned: core.owned }, { launcher: LAUNCHER, owned: false });
  await until(() => !alive(pid()), 'the command to exit');
  await core.stop();
  assert.equal(exits, 0, 'its command exiting is no unexpected stop');
  assert.equal(records().length, 1, 'nothing stopped it');
});

test('a Skalet that ends on its own is reported', async () => {
  const ended = Promise.withResolvers<[number | null, NodeJS.Signals | null]>();
  const { options } = fake('crashing');
  await startCore({ ...options, onExit: (code, signal) => ended.resolve([code, signal]) });
  assert.deepEqual(await ended.promise, [3, null]);
});

test("a failed start is reported with Skalet's own message", async () => {
  const { options } = fake('refused');
  await assert.rejects(startCore(options), { message: 'skalet: this data folder is owned by process 99' });
  await assert.rejects(startCore({ binary: path.join(folder, 'missing'), node: NODE }), /could not start: .*ENOENT/);
});

test('a launcher off loopback, or a line the schema refuses, is refused, and that Skalet is stopped', async () => {
  const refused = [
    ['elsewhere', /"launcher" is not plain http on 127\.0\.0\.1 with a port/],
    ['unlike', /start-up line is not one this shell reads: it has no "door"/],
  ] as const;
  for (const [behaviour, reason] of refused) {
    const { options, pid } = fake(behaviour);
    await assert.rejects(startCore(options), reason);
    assert.ok(pid() > 0, 'it started');
    await until(() => !alive(pid()), `the ${behaviour} Skalet to be stopped`);
  }
});

test('a Skalet that prints no start-up line in time is stopped', async () => {
  const { options, pid } = fake('silent');
  await assert.rejects(startCore({ ...options, startTimeoutMs: 1000 }), /did not start within 1 seconds/);
  assert.ok(pid() > 0, 'it started');
  await until(() => !alive(pid()), 'the Skalet to be stopped');
});

test("Skalet's other output passes through, and Skalet ends with the shell, even one that was killed", async () => {
  const { options, records, pid } = fake('started');
  const script = `import { startCore } from ${JSON.stringify(CORE)};
const core = await startCore(${JSON.stringify(options)});
console.log('launcher ' + core.launcher);
setInterval(() => {}, 1000);`;
  const shell = spawn(process.execPath, ['--input-type=module', '-e', script], {
    stdio: ['ignore', 'pipe', 'inherit'],
  });
  try {
    const seen = await firstLines(shell.stdout, (lines) => lines.length === 3);
    assert.deepEqual(seen.toSorted(), ['a line after it', 'a line before the start-up line', `launcher ${LAUNCHER}`]);
    assert.ok(alive(pid()));
    shell.kill('SIGKILL');
    await until(() => !alive(pid()), 'Skalet to end with its shell');
    assert.deepEqual(records().slice(1), [{ stopped: 'stdin' }], 'as its stdin closed');
  } finally {
    shell.kill('SIGKILL');
  }
});

test(
  'the real skalet ends with the shell that started it, even when the shell is killed',
  { skip: !existsSync(SKALET) && 'go build -o bin/skalet ./cmd/skalet in the repository first' },
  async () => {
    const data = path.join(folder, 'data');
    const script = `import { startCore } from ${JSON.stringify(CORE)};
const core = await startCore({ binary: ${JSON.stringify(SKALET)}, node: process.execPath, asMe: true });
console.log('launcher ' + core.launcher);
setInterval(() => {}, 1000);`;
    const shell = spawn(process.execPath, ['--input-type=module', '-e', script], {
      env: { ...cleanEnv(), SKALET_DATA: data, SKALET_ACCOUNT_DIR: path.join(folder, 'account') },
      stdio: ['ignore', 'pipe', 'inherit'],
    });
    try {
      const said = (await firstLines(shell.stdout, (lines) => lines.at(-1)?.startsWith('launcher ') ?? false)).at(-1);
      const owner = await until(() => claim(data), "Skalet's claim on the data folder");
      assert.equal(said, `launcher http://127.0.0.1:${owner.port}`);
      assert.ok(alive(owner.pid));
      shell.kill('SIGKILL');
      await until(() => !alive(owner.pid), 'Skalet to end with its shell');
      assert.equal(claim(data), undefined, 'it released the data folder as it ended');
    } finally {
      shell.kill('SIGKILL');
    }
  },
);

test('the shell asks Skalet how many apps are busy before it quits', async () => {
  let health: unknown = { skalet: '0.1.0', busy: 2 };
  const asked: string[] = [];
  const server = createServer((request, response) => {
    asked.push(request.url ?? '');
    response.writeHead(200, { 'content-type': 'application/json' });
    response.end(JSON.stringify(health));
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const address = server.address();
  const launcher = 'http://127.0.0.1:' + (address && typeof address === 'object' ? address.port : 0);
  try {
    assert.equal(await busyApps(launcher), 2);
    assert.deepEqual(asked, ['/api/health']);
    // Busy apps: the person is asked, and their answer decides. A signal, or a Skalet the shell didn't start, isn't.
    let questions = 0;
    const answer = (yes: boolean) => async () => {
      questions++;
      return yes;
    };
    assert.equal(await mayQuit({ owned: true, launcher }, false, answer(false)), false);
    assert.equal(await mayQuit({ owned: true, launcher }, false, answer(true)), true);
    assert.equal(await mayQuit({ owned: true, launcher }, true, answer(false)), true);
    assert.equal(await mayQuit({ owned: false, launcher }, false, answer(false)), true);
    assert.equal(questions, 2);
    for (const quiet of [{ skalet: '0.1.0' }, { busy: 0 }, { busy: 'many' }, { busy: -1 }, { busy: 1.5 }, null, []]) {
      health = quiet;
      assert.equal(await busyApps(launcher), 0, `no app is busy by ${JSON.stringify(quiet)}`);
    }
    assert.equal(await mayQuit({ owned: true, launcher }, false, answer(false)), true, 'no app busy: no question');
    assert.equal(questions, 2);
  } finally {
    await new Promise((resolve) => server.close(resolve));
  }
  assert.equal(await busyApps(launcher, 500), 0, 'a Skalet that is gone has no app busy');
});
