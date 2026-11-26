// The regular files of an npm package's tarball, a gzipped ustar archive, by their paths in the package: how the
// engine unpacks the Claude Agent SDK it fetches (claude-sdk.ts). Any other kind of entry, a path outside the package,
// or more than a package holds, refuses the whole package. Ported from Zirbel's packages/server/claude-sdk.ts.
import { posix } from 'node:path';
import { gunzipSync } from 'node:zlib';

export interface PackageLimits {
  /** The most the archive holds unpacked, in bytes. */
  unpacked: number;
  files: number;
}

const refuse = (why: string) => new Error(`The Claude Agent SDK the npm registry sent wasn't kept: ${why}.`);

/** Whether a path in the package names a file in it: relative, normalised, never through "..". */
function inPackage(path: string): boolean {
  return (
    path !== '' &&
    !/[\\\0]/.test(path) &&
    !path.endsWith('/') &&
    !posix.isAbsolute(path) &&
    posix.normalize(path) === path &&
    !path.split('/').includes('..')
  );
}

/** The package's files: each entry of the archive, by its path under the archive's `package/`. */
export function packageFiles(tarball: Buffer, limits: PackageLimits): Map<string, Buffer> {
  let archive: Buffer;
  try {
    archive = gunzipSync(tarball, { maxOutputLength: limits.unpacked });
  } catch (err) {
    const tooLarge = err instanceof RangeError && 'code' in err && err.code === 'ERR_BUFFER_TOO_LARGE';
    throw refuse(tooLarge ? 'it is larger unpacked than an SDK is' : 'it could not be unpacked');
  }
  const files = new Map<string, Buffer>();
  let paxPath: string | undefined;
  for (let at = 0; at + 512 <= archive.length;) {
    const header = archive.subarray(at, at + 512);
    if (header.every((byte) => byte === 0)) break;
    const text = (start: number, length: number) =>
      header.toString('utf8', start, start + length).replace(/\0.*$/s, '');
    const octal = (start: number, length: number) => {
      const digits = text(start, length).trim();
      if (!/^[0-7]{1,12}$/.test(digits)) throw refuse('an entry header is damaged');
      return Number.parseInt(digits, 8);
    };
    let sum = 0;
    for (let index = 0; index < 512; index++) sum += index >= 148 && index < 156 ? 32 : (header[index] ?? 0);
    if (sum !== octal(148, 8)) throw refuse('an entry header is damaged');
    const size = octal(124, 12);
    const content = archive.subarray(at + 512, at + 512 + size);
    if (content.length !== size) throw refuse('it ends inside an entry');
    at += 512 + Math.ceil(size / 512) * 512;
    const type = String.fromCharCode(header[156] ?? 0);
    // A pax header names the entry after it; a global one, or a folder, holds no file.
    if (type === 'x') {
      paxPath = /(?:^|\n)\d+ path=([^\n]*)\n/.exec(content.toString('utf8'))?.[1];
      continue;
    }
    if (type === 'g' || type === '5') {
      paxPath = undefined;
      continue;
    }
    if (type !== '0' && type !== '\0') throw refuse('it holds a link or a special file');
    const prefix = text(345, 155);
    const name = paxPath ?? (prefix ? `${prefix}/${text(0, 100)}` : text(0, 100));
    paxPath = undefined;
    const path = name.startsWith('package/') ? name.slice('package/'.length) : '';
    if (!inPackage(path)) throw refuse('a file is outside the package');
    if (files.size >= limits.files) throw refuse('it holds more files than an SDK does');
    files.set(path, content);
  }
  return files;
}
