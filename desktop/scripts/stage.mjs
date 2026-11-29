// The skalet binary as the packed app carries it (Resources/skalet/skalet, skalet.exe on Windows): the one that
// `pnpm build:binaries` cross-compiled for the target (bin/skalet-<os>-<arch>), else the checkout's own bin/skalet. The
// binary's header must name the target's system and processor, so a bundle never carries another platform's binary.
import fs from 'node:fs';
import path from 'node:path';

/** Go's names for Node's systems and processors, as the binaries' file names have them. */
const GOOS = { darwin: 'darwin', linux: 'linux', win32: 'windows' };
const GOARCH = { arm64: 'arm64', x64: 'amd64' };

/** The system and processor a binary's header names (Mach-O, ELF or PE), as Node names them. */
function machine(file) {
  const head = Buffer.alloc(1024);
  const handle = fs.openSync(file, 'r');
  try {
    fs.readSync(handle, head, 0, head.length, 0);
  } finally {
    fs.closeSync(handle);
  }
  if (head.readUInt32LE(0) === 0xfeedfacf)
    return { os: 'darwin', cpu: { 0x0100000c: 'arm64', 0x01000007: 'x64' }[head.readUInt32LE(4)] };
  if (head.readUInt32BE(0) === 0x7f454c46)
    return { os: 'linux', cpu: { 183: 'arm64', 62: 'x64' }[head.readUInt16LE(18)] };
  const pe = head.toString('latin1', 0, 2) === 'MZ' ? head.readUInt32LE(0x3c) : -1;
  if (pe >= 0 && pe + 6 <= head.length && head.toString('latin1', pe, pe + 4) === 'PE\0\0')
    return { os: 'win32', cpu: { 0x8664: 'x64', 0xaa64: 'arm64' }[head.readUInt16LE(pe + 4)] };
  return { os: 'unknown', cpu: 'unknown' };
}

/** The skalet binary for a target ({ os, cpu }, as Node names them), from the repository's bin/. */
function skaletBinary(repo, { os, cpu }) {
  const exe = os === 'win32' ? '.exe' : '';
  const target = `${GOOS[os]}/${GOARCH[cpu]}`;
  const found = [`skalet-${GOOS[os]}-${GOARCH[cpu]}${exe}`, `skalet${exe}`]
    .map((name) => path.join(repo, 'bin', name))
    .find((file) => fs.existsSync(file));
  if (!found)
    throw new Error(
      `No skalet for ${target} in bin/: in the repository, run pnpm build:binaries ${target}, or on such a machine ` +
        'go build -o bin/skalet ./cmd/skalet.',
    );
  const named = machine(found);
  if (named.os !== os || named.cpu !== cpu)
    throw new Error(`${path.relative(repo, found)} is for ${named.os}/${named.cpu}, not ${os}/${cpu}.`);
  return found;
}

/** Copies the target's skalet binary into folder as skalet (skalet.exe), executable; returns the file it came from. */
export function stageSkalet(folder, repo, target) {
  const binary = skaletBinary(repo, target);
  const staged = path.join(folder, target.os === 'win32' ? 'skalet.exe' : 'skalet');
  fs.mkdirSync(folder, { recursive: true });
  fs.copyFileSync(binary, staged);
  fs.chmodSync(staged, 0o755);
  return binary;
}
