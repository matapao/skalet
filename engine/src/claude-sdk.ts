// Anthropic's Claude Agent SDK, through which Celler runs the owner's own Claude Code. Its terms forbid passing it on,
// so no bundle holds it (scripts/build.mjs puts a stand-in in its place): the bundled engine fetches it on the first
// Claude Code turn, the version its build pinned with the hash engine/pnpm-lock.yaml holds, from the npm registry; keeps
// it only when the tarball matches that hash; and unpacks it into its private folder for the turns after. Only the SDK's
// own package comes: Celler runs the Claude Code the device has. Run from the sources, the engine has none to fetch:
// Celler loads the SDK from node_modules itself. Ported from Zirbel's packages/server/claude-sdk.ts.
import { createHash, randomUUID } from 'node:crypto';
import { existsSync, lstatSync, mkdirSync, readdirSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { packageFiles, type PackageLimits } from './package-files.ts';

/** The version and hash the lockfile holds, written in by the build (scripts/build.mjs); absent from the sources. */
declare const SKALET_CLAUDE_SDK: Pin | undefined;

export interface Pin {
  version: string;
  integrity: string;
}

const NAME = '@anthropic-ai/claude-agent-sdk';
/** Where the bundle's stand-in for the SDK (scripts/build.mjs) finds the one loaded here. */
const SLOT = Symbol.for('skalet.claude-agent-sdk');
const REGISTRY = 'https://registry.npmjs.org';
const VERSION = /^\d{1,6}\.\d{1,6}\.\d{1,6}$/;
const INTEGRITY = /^sha512-[A-Za-z0-9+/]{86}==$/;
/** Zirbel's: the most the SDK's tarball is, unpacked and in files, and how long its fetch may take. */
const LIMITS: PackageLimits & { tarball: number; fetchMs: number } = {
  tarball: 32 * 1024 * 1024,
  unpacked: 64 * 1024 * 1024,
  files: 1000,
  fetchMs: 120_000,
};
/** A fetch an engine stopped in the middle of leaves its folder; one this old is no other engine's (Zirbel's). */
const ABANDONED_MS = 60 * 60 * 1000;
/** The SDKs this process has loaded, or tried to: Node keeps a module that failed by its address, so each try has one. */
let loads = 0;

/** The work's end, or the turn's, when it is stopped first: the work goes on for the turns after. */
function untilStopped(work: Promise<void>, signal?: AbortSignal): Promise<void> {
  if (!signal) return work;
  return new Promise<void>((resolve, reject) => {
    // An aborted signal's reason is an AbortError unless whoever aborted it gave another.
    const stop = () => reject(signal.reason instanceof Error ? signal.reason : new Error(String(signal.reason)));
    if (signal.aborted) {
      stop();
      return;
    }
    signal.addEventListener('abort', stop, { once: true });
    work.then(resolve, reject).finally(() => signal.removeEventListener('abort', stop));
  });
}

/** A field of a package's manifest, whatever the manifest holds. */
function field(manifest: unknown, name: string): unknown {
  return typeof manifest === 'object' && manifest !== null ? Reflect.get(manifest, name) : undefined;
}

export class ClaudeSdk {
  private readonly folder: string;
  private readonly pin: Pin | null;
  private readonly registry: string;
  private readonly limits: typeof LIMITS;
  private fetching: Promise<void> | undefined;

  /**
   * The SDK kept in folder. `pin`: the one to fetch, or null for none, run from the sources; by default the build's.
   * `registry` and `limits` are for tests, which stand a registry of their own in.
   */
  constructor(folder: string, o: { pin?: Pin | null; registry?: string; limits?: Partial<typeof LIMITS> } = {}) {
    this.folder = folder;
    let pin = o.pin;
    if (pin === undefined) pin = typeof SKALET_CLAUDE_SDK === 'undefined' ? null : SKALET_CLAUDE_SDK;
    if (pin && (!VERSION.test(pin.version) || !INTEGRITY.test(pin.integrity)))
      throw new Error('The Claude Agent SDK pin is not a version and a sha512 hash.');
    this.pin = pin;
    this.registry = o.registry ?? REGISTRY;
    this.limits = { ...LIMITS, ...o.limits };
  }

  /** Makes the SDK ready for a Claude Code turn: the one kept, or one fetched now. True when it fetched it. */
  async ready(signal?: AbortSignal): Promise<boolean> {
    const pin = this.pin;
    if (!pin || Reflect.has(globalThis, SLOT)) return false;
    const place = join(this.folder, pin.version);
    let fetched = false;
    if (!existsSync(join(place, 'package.json'))) {
      // One fetch for the turns that start together; a turn stopped meanwhile leaves it to finish for the others.
      this.fetching ??= this.keep(pin, place).finally(() => {
        this.fetching = undefined;
      });
      await untilStopped(this.fetching, signal);
      fetched = true;
    }
    signal?.throwIfAborted();
    if (!Reflect.has(globalThis, SLOT)) Reflect.set(globalThis, SLOT, await this.load(place));
    return fetched;
  }

  /** The SDK kept in place; one that doesn't load goes, so the next turn fetches it again. */
  private async load(place: string): Promise<unknown> {
    const url = pathToFileURL(join(place, 'sdk.mjs'));
    loads += 1;
    if (loads > 1) url.searchParams.set('load', String(loads));
    try {
      return await import(url.href);
    } catch (err) {
      rmSync(place, { recursive: true, force: true });
      const why = err instanceof Error ? err.message : String(err);
      throw new Error(
        `The Claude Agent SDK kept here didn't load, so it was removed for the next turn to fetch: ${why}`,
      );
    }
  }

  /** The SDK fetched, checked against the pin, and unpacked into place, whole or not at all. */
  private async keep(pin: Pin, place: string): Promise<void> {
    const tarball = await this.download(pin);
    if (`sha512-${createHash('sha512').update(tarball).digest('base64')}` !== pin.integrity)
      throw new Error(
        "The Claude Agent SDK the npm registry sent doesn't match the engine's lockfile, so it wasn't kept.",
      );
    const files = packageFiles(tarball, this.limits);
    let manifest: unknown;
    try {
      manifest = JSON.parse(files.get('package.json')?.toString('utf8') ?? 'null');
    } catch {
      manifest = null;
    }
    if (field(manifest, 'name') !== NAME || field(manifest, 'version') !== pin.version || !files.has('sdk.mjs'))
      throw new Error('The package the npm registry sent is not the Claude Agent SDK the engine was built with.');
    mkdirSync(this.folder, { recursive: true, mode: 0o700 });
    const staging = join(this.folder, `.fetch-${randomUUID()}`);
    try {
      for (const [path, content] of files) {
        mkdirSync(dirname(join(staging, path)), { recursive: true, mode: 0o700 });
        writeFileSync(join(staging, path), content, { mode: 0o600, flag: 'wx' });
      }
      // A folder of this version without its manifest is no SDK: it goes for this one.
      if (!existsSync(join(place, 'package.json'))) rmSync(place, { recursive: true, force: true });
      try {
        renameSync(staging, place);
      } catch (error) {
        // Another engine of this owner's kept the same version first.
        if (!existsSync(join(place, 'package.json'))) throw error;
      }
    } finally {
      rmSync(staging, { recursive: true, force: true });
    }
    this.removeOthers(pin.version);
  }

  private async download({ version }: Pin): Promise<Buffer> {
    const url = `${this.registry}/${NAME}/-/claude-agent-sdk-${version}.tgz`;
    const unreachable = new Error(
      "Claude Code's SDK could not be fetched from the npm registry. Check this device's connection, and ask again.",
    );
    let response: Response;
    try {
      response = await fetch(url, { signal: AbortSignal.timeout(this.limits.fetchMs) });
    } catch {
      throw unreachable;
    }
    if (!response.ok || !response.body)
      throw new Error(`The npm registry didn't send Claude Code's SDK (HTTP ${response.status}).`);
    const tooLarge = new Error(
      "What the npm registry sent for Claude Code's SDK is larger than the SDK is, so it wasn't kept.",
    );
    const chunks: Buffer[] = [];
    let size = 0;
    try {
      for await (const chunk of response.body) {
        size += chunk.byteLength;
        if (size > this.limits.tarball) throw tooLarge;
        chunks.push(Buffer.from(chunk));
      }
    } catch (err) {
      throw err === tooLarge ? tooLarge : unreachable;
    }
    return Buffer.concat(chunks);
  }

  /** The versions an earlier engine fetched, and fetches no engine finished, go once this one is kept. */
  private removeOthers(version: string): void {
    for (const entry of readdirSync(this.folder, { withFileTypes: true })) {
      const at = join(this.folder, entry.name);
      const abandoned = entry.name.startsWith('.fetch-') && Date.now() - lstatSync(at).mtimeMs > ABANDONED_MS;
      if (entry.isDirectory() && (abandoned || (VERSION.test(entry.name) && entry.name !== version)))
        rmSync(at, { recursive: true, force: true });
    }
  }
}
