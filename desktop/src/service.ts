// Skalet's service, as the shell reaches it: the Skalet `skalet system install` set up as its own OS user, which
// announces its launcher in a file anyone on the computer may read (`serve --announce`, the start schema's record of a
// Skalet that already runs). The shell attaches to it and never starts a second Skalet while it answers. The service
// asks its owner for the owner's token on every request (internal/owner): the shell reads it from the person's own
// account folder and adds it to its requests to the service's own origins, the launcher's and the apps' owner fronts',
// and to no other. Where no service runs, the shell starts Skalet as the person only once the person chose so, a
// choice kept in the shell's own profile. No Electron import, so its tests run on plain Node.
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
/** The longest launcher's record read: one line of the start schema. */
const RECORD_BYTES = 4096;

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

/** The service at launcher, if it answers its health: a Skalet the shell attaches to and leaves running. */
export async function attach(
  launcher: string,
  token: string | undefined,
  timeoutMs = HEALTH_TIMEOUT_MS,
): Promise<Core | undefined> {
  try {
    const headers: Record<string, string> = token ? { [OWNER_HEADER]: token } : {};
    const response = await fetch(launcher + '/api/health', { headers, signal: AbortSignal.timeout(timeoutMs) });
    if (!response.ok) return undefined;
    await response.body?.cancel();
  } catch {
    return undefined;
  }
  return { launcher, owned: false, stop: async () => undefined };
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

/** The one command that sets Skalet's own user up, with this shell's own skalet: an administrator's, as the OS asks. */
export function setupCommand(platform: NodeJS.Platform, binary: string): string {
  return platform === 'win32' ? `"${binary}" system install` : `sudo "${binary}" system install`;
}
