// The skalet binary the desktop app is packed with (desktop/scripts/stage.mjs): the newer of the cross-compiled one and
// the checkout's own, for the target's system and processor only, and never one older than the Go sources.
import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, utimesSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { stageSkalet } from '../desktop/scripts/stage.mjs';

const ARM64_MAC = { os: 'darwin', cpu: 'arm64' } as const;

/** A file whose header says Mach-O for arm64, or ELF for arm64: what stage.mjs reads of a binary. */
function binary(file: string, kind: 'mac' | 'linux', mark: string, seconds: number) {
  const head = Buffer.alloc(1024);
  if (kind === 'mac') {
    head.writeUInt32LE(0xfeedfacf, 0);
    head.writeUInt32LE(0x0100000c, 4);
  } else {
    head.writeUInt32BE(0x7f454c46, 0);
    head.writeUInt16LE(183, 18);
  }
  writeFileSync(file, Buffer.concat([head, Buffer.from(mark)]));
  utimesSync(file, seconds, seconds);
}

/** A checkout with Go sources last changed at seconds, and an empty bin/. */
function checkout(t: test.TestContext, seconds: number) {
  const repo = mkdtempSync(path.join(tmpdir(), 'skalet-stage-'));
  t.after(() => rmSync(repo, { recursive: true, force: true }));
  for (const folder of ['cmd/skalet', 'internal/x', 'bin']) mkdirSync(path.join(repo, folder), { recursive: true });
  for (const file of ['cmd/skalet/main.go', 'internal/x/x.go', 'go.mod']) {
    writeFileSync(path.join(repo, file), 'package x\n');
    utimesSync(path.join(repo, file), seconds, seconds);
  }
  return repo;
}

test('the newer of the cross-compiled binary and the checkout own is the one packed', (t) => {
  const repo = checkout(t, 1000);
  binary(path.join(repo, 'bin', 'skalet-darwin-arm64'), 'mac', 'cross', 2000);
  binary(path.join(repo, 'bin', 'skalet'), 'mac', 'own', 3000);
  const into = path.join(repo, 'staged');
  assert.equal(stageSkalet(into, repo, ARM64_MAC), path.join(repo, 'bin', 'skalet'));
  assert.ok(readFileSync(path.join(into, 'skalet')).toString('latin1').endsWith('own'));

  utimesSync(path.join(repo, 'bin', 'skalet-darwin-arm64'), 4000, 4000);
  assert.equal(stageSkalet(into, repo, ARM64_MAC), path.join(repo, 'bin', 'skalet-darwin-arm64'));
});

test('a binary older than the Go sources is refused, however it is named', (t) => {
  const repo = checkout(t, 5000);
  binary(path.join(repo, 'bin', 'skalet-darwin-arm64'), 'mac', 'cross', 2000);
  binary(path.join(repo, 'bin', 'skalet'), 'mac', 'own', 3000);
  assert.throws(
    () => stageSkalet(path.join(repo, 'staged'), repo, ARM64_MAC),
    /bin\/skalet is older than the Go sources/,
  );
});

test("another system's binary is never packed", (t) => {
  const repo = checkout(t, 1000);
  binary(path.join(repo, 'bin', 'skalet'), 'linux', 'elf', 3000);
  assert.throws(() => stageSkalet(path.join(repo, 'staged'), repo, ARM64_MAC), /No skalet for darwin\/arm64/);
});

test('the first variant is packed with a binary built as first, never the full one', (t) => {
  const repo = checkout(t, 1000);
  binary(path.join(repo, 'bin', 'skalet'), 'mac', 'full', 3000);
  const first = { ...ARM64_MAC, variant: 'first' } as const;
  assert.throws(
    () => stageSkalet(path.join(repo, 'staged'), repo, first),
    /No skalet-first for darwin\/arm64.*--variant first/,
  );
  binary(path.join(repo, 'bin', 'skalet-darwin-arm64-first'), 'mac', 'first', 2000);
  const into = path.join(repo, 'staged');
  assert.equal(stageSkalet(into, repo, first), path.join(repo, 'bin', 'skalet-darwin-arm64-first'));
  assert.ok(readFileSync(path.join(into, 'skalet')).toString('latin1').endsWith('first'));
});
