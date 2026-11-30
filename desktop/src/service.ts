// Skalet's service, as the shell reaches it: the Skalet `skalet system install` set up as its own OS user, which
// announces its launcher in a file anyone on the computer may read (`serve --announce`, the start schema's record of a
// Skalet that already runs). The shell attaches to it and never starts a second Skalet while it answers. The service
// asks its owner for the owner's token on every request (internal/owner): the shell reads it from the person's own
// account folder and adds it to its requests to the service's own origins, the launcher's and the apps' owner fronts',
// and to no other, and only while that launcher proves it holds the token's hash (OwnerOrigins). Where no service
// runs, the shell starts Skalet as the person only once the person chose so, a choice kept in the shell's own profile.
// No Electron import, so its tests run on plain Node.
import { createHash, createHmac, randomBytes, timingSafeEqual } from 'node:crypto';
import { readFileSync, renameSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import type { Core } from './core.js';
import { launcherOrigin } from './routes.js';
import { readStart } from './start.js';

/** The header the service reads the owner's token from. */
export const OWNER_HEADER = 'x-skalet-owner';
/** The longest owner's token read from its file: base64url of 32 bytes is 43 characters. */
const TOKEN_CHARS = 128;
/** How long the service may take to answer its health, on a computer just started. */
const HEALTH_TIMEOUT_MS = 3000;
/** The longest launcher's record, or health, read: one line of the start schema. */
const RECORD_BYTES = 4096;
/** The longest list of apps read for their owner fronts: hundreds of apps, each a few hundred bytes. */
const APPS_BYTES = 4 << 20;

type Env = Readonly<Record<string, string | undefined>>;
type Read = (file: string) => string;
const readText: Read = (file) => readFileSync(file, 'utf8');

/** Where the service announces its launcher on each system (internal/system's layout). */
export function announcePath(platform: NodeJS.Platform, env: Env): string {
  if (platform === 'darwin') return '/Library/Application Support/Skalet/run/launcher';
  if (platform === 'win32') {
    const data = env.ProgramData?.includes(':\\') ? env.ProgramData.replace(/\\+$/, '') : 'C:\\ProgramData';
    return `${data}\\Skalet\\run\\launcher`;
  }
  return '/run/skalet/launcher';
}

/** The launcher a service announces at file, if the file holds the record of a Skalet that runs, as the schema has it. */
export function readAnnounced(file: string, read: Read = readText): string | undefined {
  let text: string;
  try {
    text = read(file);
  } catch {
    return undefined;
  }
  if (text.length > RECORD_BYTES) return undefined;
  try {
    const value: unknown = JSON.parse(text);
    if (value === null || typeof value !== 'object' || Array.isArray(value)) return undefined;
    const start = readStart(value);
    return start.existing ? launcherOrigin(start.launcher) : undefined;
  } catch {
    return undefined;
  }
}

/** The person's account folder, as internal/paths finds it: SKALET_ACCOUNT_DIR, else the system's place for it. */
export function accountFolder(platform: NodeJS.Platform, env: Env, home: string): string {
  if (env.SKALET_ACCOUNT_DIR) return env.SKALET_ACCOUNT_DIR;
  if (platform === 'darwin') return path.join(home, 'Library', 'Application Support', 'Skalet');
  if (platform === 'win32') return path.join(env.LOCALAPPDATA || path.join(home, 'AppData', 'Local'), 'Skalet');
  return path.join(env.XDG_CONFIG_HOME || path.join(home, '.config'), 'Skalet');
}

/** The owner's token in the person's account folder, which `skalet system install` left there; undefined without. */
export function readOwnerToken(account: string, read: Read = readText): string | undefined {
  try {
    const token = read(path.join(account, 'owner-token')).trim();
    return token && token.length <= TOKEN_CHARS ? token : undefined;
  } catch {
    return undefined;
  }
}

/** A request's body as text, read no further than max characters; undefined for one longer. */
async function bounded(response: Response, max: number): Promise<string | undefined> {
  const reader = response.body?.getReader();
  if (!reader) return '';
  const decoder = new TextDecoder();
  let text = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return text + decoder.decode();
    text += decoder.decode(value, { stream: true });
    if (text.length > max) {
      await reader.cancel();
      return undefined;
    }
  }
}

/** What a Skalet's health says of it: its version and its boot, which a start of its own changes. */
export type Health = { skalet: string; boot: string };

/** The health of the Skalet at launcher, if it answers as a Skalet does. Asked with no owner's token. */
export async function readHealth(launcher: string, timeoutMs = HEALTH_TIMEOUT_MS): Promise<Health | undefined> {
  try {
    const response = await fetch(launcher + '/api/health', {
      redirect: 'error',
      signal: AbortSignal.timeout(timeoutMs),
    });
    const text = await bounded(response, RECORD_BYTES);
    if (!response.ok || text === undefined) return undefined;
    const health = JSON.parse(text) as { boot?: unknown; skalet?: unknown } | null;
    if (typeof health?.boot !== 'string') return undefined;
    return { boot: health.boot, skalet: typeof health.skalet === 'string' ? health.skalet : '' };
  } catch {
    return undefined;
  }
}

/** The service at launcher, if it answers its health as a Skalet does: one the shell attaches to and leaves running.
 *  Health asks for no owner's token, and gets none: the token goes only where proves() says. */
export async function attach(launcher: string, timeoutMs = HEALTH_TIMEOUT_MS): Promise<Core | undefined> {
  return (await readHealth(launcher, timeoutMs)) ? { launcher, owned: false, stop: async () => undefined } : undefined;
}

/** Where Skalet's owner asks it to start again from its program, as after an update (update.ts). */
export const RESTART_PATH = '/api/owner/restart';

/** Where a service proves it holds the owner's token's hash, before the shell sends it the token (internal/owner). */
export const PROOF_PATH = '/api/owner/proof';
/** A proof's nonce: 32 random bytes, in hex, new for each proof, so no answer serves twice. */
const NONCE_BYTES = 32;
/** The longest proof read: a boot id and 64 hex characters. */
const PROOF_BYTES = 4096;
/** How long a proof, and the owner fronts the service listed after it, serve before the token goes anywhere again: a
 *  program that took one of those ports since gets it within this at most. */
export const PROOF_FRESH_MS = 2000;

/** How the shell's own requests go: Node's fetch here, a session of the shell's own (through the SSH connection's
 *  proxy, for a Skalet on another computer) in the app. Neither follows a redirect: each request says so. */
export type Fetch = (url: string, init: RequestInit) => Promise<Response>;

/** What a Skalet holding the hash of token answers for nonce on port: hex of HMAC-SHA256, keyed by the token's SHA-256,
 *  of the nonce and the launcher's port (internal/owner's Gate.Prove). */
export function proofOf(token: string, nonce: string, port: number): string {
  const key = createHash('sha256').update(token).digest();
  return createHmac('sha256', key).update(`skalet owner proof\0${nonce}\0${port}`).digest('hex');
}

/** What a launcher answers when asked to prove it holds the hash of the token: it proves it; it has no hash to prove,
 *  as a Skalet run as the person (404), which asks for no token; or anything else, which never gets the token. */
export type Proof = 'proven' | 'none' | 'failed';

/** Whether the Skalet at launcher proves, for a new nonce and its own port, that it holds the hash of token: asked
 *  with no token, and compared in constant time. */
async function proves(fetchWith: Fetch, launcher: string, token: string): Promise<Proof> {
  const nonce = randomBytes(NONCE_BYTES).toString('hex');
  try {
    const port = Number(new URL(launcher).port);
    const response = await fetchWith(`${launcher}${PROOF_PATH}?nonce=${nonce}`, {
      redirect: 'error',
      signal: AbortSignal.timeout(HEALTH_TIMEOUT_MS),
    });
    const text = await bounded(response, PROOF_BYTES);
    if (response.status === 404) return 'none';
    if (response.status !== 200 || text === undefined) return 'failed';
    const answer: unknown = (JSON.parse(text) as { proof?: unknown } | null)?.proof;
    if (typeof answer !== 'string') return 'failed';
    const got = Buffer.from(answer);
    const want = Buffer.from(proofOf(token, nonce, port));
    return got.length === want.length && timingSafeEqual(got, want) ? 'proven' : 'failed';
  } catch {
    return 'failed';
  }
}

/** The origins the owner's token goes to: the service's launcher once it proved it holds the token's hash, and the
 *  apps' owner fronts it listed then; none while it can't. Proved and listed again once PROOF_FRESH_MS passed, by
 *  one renewal that every request waiting on it shares. */
export class OwnerOrigins {
  readonly #launcher: string;
  readonly #token: string;
  readonly #fetch: Fetch;
  readonly #now: () => number;
  #origins: ReadonlySet<string> = new Set();
  #proof: Proof = 'failed';
  #at = Number.NEGATIVE_INFINITY;
  #renewing: Promise<void> | undefined;

  constructor(launcher: string, token: string, fetchWith: Fetch, now: () => number = Date.now) {
    this.#launcher = launcher;
    this.#token = token;
    this.#fetch = fetchWith;
    this.#now = now;
  }

  /** The origins now: proved again first, when the last proof is PROOF_FRESH_MS old. */
  async current(): Promise<ReadonlySet<string>> {
    if (this.#now() - this.#at < PROOF_FRESH_MS) return this.#origins;
    this.#renewing ??= this.#renew().finally(() => {
      this.#renewing = undefined;
    });
    await this.#renewing;
    return this.#origins;
  }

  /** What the launcher answers now: it proves it, it has nothing to prove, or it fails. */
  async proof(): Promise<Proof> {
    await this.current();
    return this.#proof;
  }

  async #renew() {
    let origins: ReadonlySet<string> = new Set();
    this.#proof = await proves(this.#fetch, this.#launcher, this.#token);
    if (this.#proof === 'proven') {
      origins = new Set([this.#launcher]);
      try {
        const response = await this.#fetch(this.#launcher + '/api/apps', {
          headers: { [OWNER_HEADER]: this.#token },
          redirect: 'error',
          signal: AbortSignal.timeout(HEALTH_TIMEOUT_MS),
        });
        const text = await bounded(response, APPS_BYTES);
        if (response.ok && text !== undefined) origins = ownerOrigins(this.#launcher, JSON.parse(text));
      } catch {
        // the launcher alone, which just proved it
      }
    }
    this.#origins = origins;
    this.#at = this.#now();
  }

  /** A request's headers as they go: an owner's header someone else set taken off, and the token on only for an
   *  origin proven now, never on a proof's own request. */
  async headers(url: string, given: Readonly<Record<string, string>>): Promise<Record<string, string>> {
    const headers: Record<string, string> = {};
    for (const [name, value] of Object.entries(given)) if (name.toLowerCase() !== OWNER_HEADER) headers[name] = value;
    const origin = launcherOrigin(url);
    if (origin === undefined || new URL(url).pathname === PROOF_PATH) return headers;
    if ((await this.current()).has(origin)) headers[OWNER_HEADER] = this.#token;
    return headers;
  }
}

/** The origins a service serves the owner on: its launcher's and its apps' owner fronts', as /api/apps lists them. */
export function ownerOrigins(launcher: string, apps: unknown): Set<string> {
  const origins = new Set([launcher]);
  const listed = (apps as { apps?: unknown } | null)?.apps;
  if (!Array.isArray(listed)) return origins;
  for (const app of listed as { open?: unknown; listeners?: unknown }[]) {
    const addresses: unknown[] = [app.open];
    if (Array.isArray(app.listeners))
      for (const listener of app.listeners as { audience?: unknown; url?: unknown }[])
        if (listener.audience === 'owner') addresses.push(listener.url);
    for (const address of addresses) {
      const origin = typeof address === 'string' ? launcherOrigin(address) : undefined;
      if (origin) origins.add(origin);
    }
  }
  return origins;
}

/** Whether a request's address is one of origins: plain http on 127.0.0.1, its port named, and nothing else. */
export function ownerOrigin(address: string, origins: ReadonlySet<string>): boolean {
  const origin = launcherOrigin(address);
  return origin !== undefined && origins.has(origin);
}

/** How Skalet runs where no service does: as the person, by their choice, or as its own user once set up. */
export type Choice = 'as-me' | 'own-user';

/** The person's choice in the shell's profile, if they made one. */
export function readChoice(file: string, read: Read = readText): Choice | undefined {
  try {
    const value = (JSON.parse(read(file)) as { choice?: unknown } | null)?.choice;
    return value === 'as-me' || value === 'own-user' ? value : undefined;
  } catch {
    return undefined;
  }
}

/** Keeps the person's choice in the shell's profile, whole: written beside, then renamed over. */
export function writeChoice(file: string, choice: Choice, now = new Date()) {
  const next = file + '.next';
  writeFileSync(next, JSON.stringify({ choice, at: now.toISOString() }) + '\n', { mode: 0o600 });
  renameSync(next, file);
}
