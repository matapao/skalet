// The skalet binary as the packed app carries it (Resources/skalet/skalet, skalet.exe on Windows): the newer of the
// one `pnpm build:binaries` cross-compiled for the target (bin/skalet-<os>-<arch>) and the checkout's own bin/skalet,
// and never one older than the Go sources, so a bundle never carries a binary that lacks what the code has now (one
// from before `skalet system` made an installer that failed). The binary's header must name the target's system and
// processor, so a bundle never carries another platform's binary.
import fs from 'node:fs';
import path from 'node:path';

/** Go's names for Node's systems and processors, as the binaries' file names have them. */
/** @typedef {{ os: 'darwin' | 'linux' | 'win32', cpu: 'arm64' | 'x64', variant?: 'full' | 'first' }} Target A system
 *  and processor, as Node names them, and the variant of the build (full when not said). */

/** @type {Record<Target['os'], string>} */
const GOOS = { darwin: 'darwin', linux: 'linux', win32: 'windows' };
/** @type {Record<Target['cpu'], string>} */
const GOARCH = { arm64: 'arm64', x64: 'amd64' };

/** The system and processor a binary's header names (Mach-O, ELF or PE), as Node names them. */
/** @param {string} file @returns {{ os: string, cpu: string | undefined }} */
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

/** When the newest Go source (go.mod, go.sum and every .go file under cmd/ and internal/) last changed. */
/** @param {string} repo @returns {number} */
function sourcesChanged(repo) {
  let newest = 0;
  /** @param {string} folder */
  const visit = (folder) => {
    for (const entry of fs.readdirSync(folder, { withFileTypes: true })) {
      const file = path.join(folder, entry.name);
      if (entry.isDirectory()) visit(file);
      else if (entry.name.endsWith('.go')) newest = Math.max(newest, fs.statSync(file).mtimeMs);
    }
  };
  for (const folder of ['cmd', 'internal']) visit(path.join(repo, folder));
  for (const file of ['go.mod', 'go.sum'])
    if (fs.existsSync(path.join(repo, file))) newest = Math.max(newest, fs.statSync(path.join(repo, file)).mtimeMs);
  return newest;
}

/** The skalet binary for a target ({ os, cpu, variant }, as Node names them), from the repository's bin/: the newer of
 *  the two the variant's build names (first's carry -first, scripts/build-binaries.mjs), and refused when it is older
 *  than the Go sources. */
/** @param {string} repo @param {Target} target @returns {string} */
function skaletBinary(repo, { os, cpu, variant = 'full' }) {
  const exe = os === 'win32' ? '.exe' : '';
  const suffix = variant === 'full' ? '' : '-' + variant;
  const target = `${GOOS[os]}/${GOARCH[cpu]}`;
  const build =
    variant === 'full'
      ? `in the repository, run pnpm build:binaries ${target}, or on such a machine go build -o bin/skalet ./cmd/skalet`
      : `in the repository, run pnpm build:binaries --variant ${variant} ${target}`;
  const found = [`skalet-${GOOS[os]}-${GOARCH[cpu]}${suffix}${exe}`, `skalet${suffix}${exe}`]
    .map((name) => path.join(repo, 'bin', name))
    .filter((file) => fs.existsSync(file) && machine(file).os === os && machine(file).cpu === cpu)
    .sort((a, b) => fs.statSync(b).mtimeMs - fs.statSync(a).mtimeMs)[0];
  if (!found) throw new Error(`No skalet${suffix} for ${target} in bin/: ${build}.`);
  if (fs.statSync(found).mtimeMs < sourcesChanged(repo))
    throw new Error(`${path.relative(repo, found)} is older than the Go sources: ${build}.`);
  return found;
}

/** Copies the target's skalet binary into folder as skalet (skalet.exe), executable; returns the file it came from.
 *  @param {string} folder @param {string} repo @param {Target} target @returns {string} */
export function stageSkalet(folder, repo, target) {
  const binary = skaletBinary(repo, target);
  const staged = path.join(folder, target.os === 'win32' ? 'skalet.exe' : 'skalet');
  fs.mkdirSync(folder, { recursive: true });
  fs.copyFileSync(binary, staged);
  fs.chmodSync(staged, 0o755);
  return binary;
}
