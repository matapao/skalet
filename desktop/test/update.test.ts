// Skalet's program kept as new as the shell's, with no password (update.ts): which version is newer (fast-check), when
// the program is replaced and when it is left, how it is replaced on each system, and Skalet asked to start again
// from it and waited for, against real files in a folder of the test's own and a stand-in Skalet on loopback.
import assert from 'node:assert/strict';
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, test } from 'node:test';
import fc from 'fast-check';
import { OWNER_HEADER, OwnerOrigins, PROOF_PATH, proofOf, type Fetch } from '../src/service.js';
import {
  compareVersions,
  fileHash,
  keepUpdated,
  programPath,
  replaceProgram,
  skaletVersion,
  updateProgram,
  writable,
  type UpdateDeps,
} from '../src/update.js';

const dir = mkdtempSync(path.join(tmpdir(), 'skalet-update-'));
after(() => rmSync(dir, { recursive: true, force: true }));
let made = 0;
/** A folder of its own for one case. */
function folder(): string {
  const at = path.join(dir, String(made++));
  mkdirSync(at);
  return at;
}
const posix = process.platform !== 'win32';
const root = posix && process.getuid?.() === 0;

test("Skalet's program is where its install keeps it on each system", () => {
  assert.equal(programPath('darwin', {}), '/Library/Application Support/Skalet/bin/skalet');
  assert.equal(programPath('linux', {}), '/usr/local/lib/skalet/skalet');
  assert.equal(programPath('win32', { ProgramFiles: 'D:\\Programs\\' }), 'D:\\Programs\\Skalet\\skalet.exe');
  assert.equal(programPath('win32', {}), 'C:\\Program Files\\Skalet\\skalet.exe');
});

test('versions compare by their numbers, before any suffix; none to compare is the same (fast-check)', () => {
  assert.equal(compareVersions('0.2.0', '0.1.9'), 1);
  assert.equal(compareVersions('0.1.0', '0.1.0-dev'), 0);
  assert.equal(compareVersions('1.0', '1.0.0'), 0);
  assert.equal(compareVersions('v1.10.0', '1.9.9'), 1);
  assert.equal(compareVersions('dev', '1.0.0'), 0);
  const version = fc.array(fc.nat(30), { minLength: 1, maxLength: 4 }).map((parts) => parts.join('.'));
  fc.assert(
    fc.property(version, version, (a, b) => {
      assert.equal(compareVersions(a, b), -compareVersions(b, a) || 0);
      assert.equal(compareVersions(a, a), 0);
    }),
  );
});

test('a file is hashed, and one that is not there has none; a folder is writable or not', async () => {
  const at = folder();
  writeFileSync(path.join(at, 'a'), 'abc');
  assert.equal(await fileHash(path.join(at, 'a')), 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
  assert.equal(await fileHash(path.join(at, 'missing')), undefined);
  assert.equal(await writable(path.join(at, 'a')), true);
  assert.equal(await writable(path.join(at, 'nowhere', 'skalet')), false);
});

test("a folder the person can't write is left as it is", { skip: !posix || root }, async () => {
  const at = folder();
  writeFileSync(path.join(at, 'skalet'), 'old');
  chmodSync(at, 0o555);
  try {
    assert.equal(await writable(path.join(at, 'skalet')), false);
  } finally {
    chmodSync(at, 0o755);
  }
});

test('the program is replaced beside itself and renamed over; on Windows the running one goes aside first', async () => {
  const at = folder();
  const binary = path.join(at, 'new-skalet');
  const program = path.join(at, 'skalet');
  writeFileSync(binary, 'new');
  writeFileSync(program, 'old');
  await replaceProgram(binary, program, 'darwin');
  assert.equal(readFileSync(program, 'utf8'), 'new');
  assert.ok(!existsSync(program + '.new'));
  if (posix) assert.equal(statSync(program).mode & 0o777, 0o755);
  writeFileSync(binary, 'newer');
  await replaceProgram(binary, program, 'win32');
  assert.equal(readFileSync(program, 'utf8'), 'newer');
  assert.equal(readFileSync(program + '.old', 'utf8'), 'new');
});

/** An update with its programs in a folder of its own, and Skalet stood in for: its version, whether it takes the
 *  restart, and the boots it answers with after. */
function updating(o: {
  ours: string;
  running: string;
  same?: boolean;
  restart?: boolean;
  boots?: (string | undefined)[];
}) {
  const at = folder();
  const binary = path.join(at, 'bundled');
  const program = path.join(at, 'skalet');
  writeFileSync(binary, 'bundled skalet');
  writeFileSync(program, o.same ? 'bundled skalet' : 'installed skalet');
  const said: string[] = [];
  let restarts = 0;
  let clock = 0;
  const boots = o.boots ?? ['b2'];
  const deps: UpdateDeps = {
    platform: process.platform,
    binary,
    program,
    running: { version: o.running, boot: 'b1' },
    version: async () => o.ours + '\n',
    restart: async () => {
      restarts++;
      return o.restart ?? true;
    },
    boot: async () => boots.shift(),
    log: (message) => said.push(message),
    wait: async (ms) => {
      clock += ms;
    },
    now: () => clock,
    restartMs: 2000,
  };
  return { deps, program, said, restarts: () => restarts };
}

test('an older or the same program stays; a newer one, or the same version built otherwise, replaces it', async () => {
  const older = updating({ ours: '0.1.0', running: '0.2.0' });
  assert.equal(await updateProgram(older.deps), 'current');
  assert.equal(readFileSync(older.program, 'utf8'), 'installed skalet', 'never an older one');
  const same = updating({ ours: '0.2.0', running: '0.2.0', same: true });
  assert.equal(await updateProgram(same.deps), 'current');
  assert.equal(same.restarts(), 0);
  const rebuilt = updating({ ours: '0.2.0', running: '0.2.0', boots: [undefined, 'b1', 'b2'] });
  assert.equal(await updateProgram(rebuilt.deps), 'updated');
  assert.equal(readFileSync(rebuilt.program, 'utf8'), 'bundled skalet');
  assert.equal(rebuilt.restarts(), 1);
  const newer = updating({ ours: '0.3.0', running: '0.2.0' });
  assert.equal(await updateProgram(newer.deps), 'updated');
});

test("a program the shell can't replace is left and logged; a refused restart or a silent Skalet is a failure", async () => {
  const unwritable = updating({ ours: '0.3.0', running: '0.2.0' });
  unwritable.deps.program = path.join(dir, 'no-such-folder', 'skalet');
  assert.equal(await updateProgram(unwritable.deps), 'skipped');
  assert.match(unwritable.said[0] ?? '', /can't replace with 0\.3\.0/);
  const refused = updating({ ours: '0.3.0', running: '0.2.0', restart: false });
  assert.equal(await updateProgram(refused.deps), 'failed');
  assert.match(refused.said[0] ?? '', /refused to start again/);
  const silent = updating({ ours: '0.3.0', running: '0.2.0', boots: [] });
  assert.equal(await updateProgram(silent.deps), 'failed');
  assert.match(silent.said[0] ?? '', /didn't answer again within 2 s/);
  const blocked = updating({ ours: '0.3.0', running: '0.2.0' });
  rmSync(blocked.program);
  mkdirSync(blocked.program);
  writeFileSync(path.join(blocked.program, 'inside'), 'x');
  assert.equal(await updateProgram(blocked.deps), 'failed', 'a program that is a folder with files is not replaced');
  assert.match(blocked.said[0] ?? '', /wasn't replaced/);
});

test("a skalet's version is what `skalet version` prints; a program that fails says so", { skip: !posix }, async () => {
  const at = folder();
  const script = path.join(at, 'skalet');
  writeFileSync(script, '#!/bin/sh\n[ "$1" = version ] && echo 1.2.3 && exit 0\nexit 2\n', { mode: 0o755 });
  assert.equal(await skaletVersion(script), '1.2.3');
  await assert.rejects(skaletVersion(path.join(at, 'missing')), /missing version/);
});

test(
  'keeping Skalet up to date asks it, as its owner, to start again from its new program',
  { skip: !posix },
  async () => {
    const token = 'the-owners-token';
    let boot = 'b1';
    const restarts: (string | undefined)[] = [];
    const origins: (string | undefined)[] = [];
    const server = createServer((request, response) => {
      const url = new URL(request.url ?? '/', 'http://x');
      const port = (server.address() as AddressInfo).port;
      if (url.pathname === '/api/health') response.writeHead(200).end(JSON.stringify({ skalet: '0.0.1', boot }));
      else if (url.pathname === PROOF_PATH)
        response
          .writeHead(200)
          .end(JSON.stringify({ proof: proofOf(token, url.searchParams.get('nonce') ?? '', port) }));
      else if (url.pathname === '/api/owner/restart' && request.method === 'POST') {
        restarts.push(request.headers[OWNER_HEADER] as string | undefined);
        origins.push(request.headers.origin);
        boot = 'b2';
        response.writeHead(202).end('{}');
      } else response.writeHead(404).end();
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    const launcher = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    const at = folder();
    const binary = path.join(at, 'bundled');
    writeFileSync(binary, '#!/bin/sh\necho 0.0.2\n', { mode: 0o755 });
    const program = path.join(at, 'skalet');
    writeFileSync(program, 'installed');
    const fetching: Fetch = (url, init) => fetch(url, init);
    const said: string[] = [];
    try {
      const keeping = {
        launcher,
        owner: new OwnerOrigins(launcher, token, fetching),
        fetch: fetching,
        binary,
        platform: process.platform,
        env: {},
        log: (message: string) => said.push(message),
      };
      assert.equal(await keepUpdated({ ...keeping, program }), 'updated');
      assert.deepEqual(restarts, [token], 'asked once, with the token: the launcher proved it holds its hash');
      assert.deepEqual(origins, [launcher], "with the launcher's own origin, as Skalet's origin check asks");
      assert.equal(readFileSync(program, 'utf8'), readFileSync(binary, 'utf8'));
      assert.equal(await keepUpdated({ ...keeping, launcher: 'http://127.0.0.1:9' }), 'current', 'no Skalet: nothing');
    } finally {
      await new Promise((resolve) => server.close(resolve));
    }
  },
);
